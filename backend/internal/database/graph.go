package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
)

func decodeGraphTags(notePath, raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	var tags []string
	if err := json.Unmarshal([]byte(raw), &tags); err != nil {
		return nil, fmt.Errorf("decode tags for %s: %w", notePath, err)
	}
	return tags, nil
}

func decodeContextNoteJSON(notePath, tagsRaw, headingsRaw string, item *ContextNote) error {
	if tagsRaw != "" {
		if err := json.Unmarshal([]byte(tagsRaw), &item.Tags); err != nil {
			return fmt.Errorf("decode tags for %s: %w", notePath, err)
		}
	}
	if headingsRaw != "" {
		if err := json.Unmarshal([]byte(headingsRaw), &item.Headings); err != nil {
			return fmt.Errorf("decode headings for %s: %w", notePath, err)
		}
	}
	return nil
}

func focusedEdgesTx(ctx context.Context, tx *sql.Tx, linkIdx *LinkIndex, focus string) ([]GraphEdge, map[string]struct{}, error) {
	edgeIndex := map[string]int{}
	edges := []GraphEdge{}
	neighbors := map[string]struct{}{}
	addEdge := func(src, target, relType string) {
		if target == "" || target == src {
			return
		}
		key := src + "\x00" + target
		if idx, ok := edgeIndex[key]; ok {
			for _, existing := range edges[idx].Types {
				if existing == relType {
					return
				}
			}
			edges[idx].Types = append(edges[idx].Types, relType)
			return
		}
		edgeIndex[key] = len(edges)
		edges = append(edges, GraphEdge{Source: src, Target: target, Type: relType, Types: []string{relType}})
		if src == focus {
			neighbors[target] = struct{}{}
		}
		if target == focus {
			neighbors[src] = struct{}{}
		}
	}

	outRows, err := tx.QueryContext(ctx, `SELECT source_path, target_slug, relation_type FROM relationships WHERE source_path=? ORDER BY target_slug, relation_type`, focus)
	if err != nil {
		return nil, nil, err
	}
	for outRows.Next() {
		var src, slug, relType string
		if err := outRows.Scan(&src, &slug, &relType); err != nil {
			_ = outRows.Close()
			return nil, nil, err
		}
		target, _ := linkIdx.Resolve(slug)
		addEdge(src, target, relType)
	}
	if err := outRows.Err(); err != nil {
		_ = outRows.Close()
		return nil, nil, err
	}
	if err := outRows.Close(); err != nil {
		return nil, nil, err
	}

	candidates := linkIdx.resolvingSlugs(focus)
	if len(candidates) > 0 {
		const chunkSize = 500
		for start := 0; start < len(candidates); start += chunkSize {
			end := start + chunkSize
			if end > len(candidates) {
				end = len(candidates)
			}
			chunk := candidates[start:end]
			args := make([]any, 0, len(chunk)+1)
			for _, slug := range chunk {
				args = append(args, slug)
			}
			args = append(args, focus)
			querySQL := `SELECT source_path, target_slug, relation_type FROM relationships WHERE target_slug IN (` + makePlaceholders(len(chunk)) + `) AND source_path <> ? ORDER BY source_path, target_slug, relation_type`
			inRows, err := tx.QueryContext(ctx, querySQL, args...)
			if err != nil {
				return nil, nil, err
			}
			for inRows.Next() {
				var src, slug, relType string
				if err := inRows.Scan(&src, &slug, &relType); err != nil {
					_ = inRows.Close()
					return nil, nil, err
				}
				target, _ := linkIdx.Resolve(slug)
				if target == focus {
					addEdge(src, target, relType)
				}
			}
			if err := inRows.Err(); err != nil {
				_ = inRows.Close()
				return nil, nil, err
			}
			if err := inRows.Close(); err != nil {
				return nil, nil, err
			}
		}
	}
	return edges, neighbors, nil
}

func (d *Database) graphLinkIndexTx(ctx context.Context, tx *sql.Tx) (*LinkIndex, error) {
	return loadLinkIndex(ctx, tx)
}

func (d *Database) Graph(ctx context.Context, focus string) ([]GraphNode, []GraphEdge, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tx, err := d.Reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()

	if focus != "" {
		return d.graphFocusedTx(ctx, tx, focus)
	}

	rows, err := tx.QueryContext(ctx, `SELECT path,title,summary,summary_short,description,doc_type,tags_json FROM notes ORDER BY path`)
	if err != nil {
		return nil, nil, err
	}
	nodes := []GraphNode{}
	linkIdx := newLinkIndex()
	for rows.Next() {
		var n GraphNode
		var tags string
		if err := rows.Scan(&n.Path, &n.Title, &n.Summary, &n.SummaryShort, &n.Description, &n.DocType, &tags); err != nil {
			_ = rows.Close()
			return nil, nil, err
		}
		decodedTags, err := decodeGraphTags(n.Path, tags)
		if err != nil {
			_ = rows.Close()
			return nil, nil, err
		}
		n.Tags = decodedTags
		n.ID = n.Path
		nodes = append(nodes, n)
		linkIdx.addNote(n.Path, n.Title)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, nil, err
	}
	if err := linkIdx.loadAliases(ctx, tx); err != nil {
		return nil, nil, err
	}

	erows, err := tx.QueryContext(ctx, `SELECT source_path,target_slug,relation_type FROM relationships ORDER BY source_path,target_slug,relation_type`)
	if err != nil {
		return nil, nil, err
	}
	edgeIndex := map[string]int{}
	degrees := map[string]int{}
	edges := []GraphEdge{}
	for erows.Next() {
		var src, slug, relType string
		if err := erows.Scan(&src, &slug, &relType); err != nil {
			_ = erows.Close()
			return nil, nil, err
		}
		target, _ := linkIdx.Resolve(slug)
		if target == "" || target == src {
			continue
		}
		key := src + "\x00" + target
		if idx, ok := edgeIndex[key]; ok {
			duplicate := false
			for _, existing := range edges[idx].Types {
				if existing == relType {
					duplicate = true
					break
				}
			}
			if !duplicate {
				edges[idx].Types = append(edges[idx].Types, relType)
			}
			continue
		}
		edgeIndex[key] = len(edges)
		edges = append(edges, GraphEdge{Source: src, Target: target, Type: relType, Types: []string{relType}})
		degrees[src]++
		degrees[target]++
	}
	if err := erows.Err(); err != nil {
		_ = erows.Close()
		return nil, nil, err
	}
	if err := erows.Close(); err != nil {
		return nil, nil, err
	}
	for i := range nodes {
		nodes[i].Degree = degrees[nodes[i].ID]
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return nodes, edges, nil
}

func (d *Database) graphFocusedTx(ctx context.Context, tx *sql.Tx, focus string) ([]GraphNode, []GraphEdge, error) {
	var focusNode GraphNode
	var focusTags string
	err := tx.QueryRowContext(ctx, `SELECT path,title,summary,summary_short,description,doc_type,tags_json FROM notes WHERE path=?`, focus).
		Scan(&focusNode.Path, &focusNode.Title, &focusNode.Summary, &focusNode.SummaryShort, &focusNode.Description, &focusNode.DocType, &focusTags)
	if err == sql.ErrNoRows {
		return []GraphNode{}, []GraphEdge{}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	decodedTags, err := decodeGraphTags(focusNode.Path, focusTags)
	if err != nil {
		return nil, nil, err
	}
	focusNode.Tags = decodedTags
	focusNode.ID = focusNode.Path

	linkIdx, err := d.graphLinkIndexTx(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	edges, neighborSet, err := focusedEdgesTx(ctx, tx, linkIdx, focus)
	if err != nil {
		return nil, nil, err
	}
	nodeMap := map[string]GraphNode{focus: focusNode}
	if len(neighborSet) > 0 {
		paths := make([]string, 0, len(neighborSet))
		for p := range neighborSet {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		const chunkSize = 500
		for start := 0; start < len(paths); start += chunkSize {
			end := start + chunkSize
			if end > len(paths) {
				end = len(paths)
			}
			chunk := paths[start:end]
			args := make([]any, len(chunk))
			for i, p := range chunk {
				args[i] = p
			}
			querySQL := `SELECT path,title,summary,summary_short,description,doc_type,tags_json FROM notes WHERE path IN (` + makePlaceholders(len(chunk)) + `)`
			rows, err := tx.QueryContext(ctx, querySQL, args...)
			if err != nil {
				return nil, nil, err
			}
			for rows.Next() {
				var n GraphNode
				var tags string
				if err := rows.Scan(&n.Path, &n.Title, &n.Summary, &n.SummaryShort, &n.Description, &n.DocType, &tags); err != nil {
					_ = rows.Close()
					return nil, nil, err
				}
				dtags, err := decodeGraphTags(n.Path, tags)
				if err != nil {
					_ = rows.Close()
					return nil, nil, err
				}
				n.Tags = dtags
				n.ID = n.Path
				nodeMap[n.Path] = n
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return nil, nil, err
			}
			if err := rows.Close(); err != nil {
				return nil, nil, err
			}
		}
	}

	filteredEdges := make([]GraphEdge, 0, len(edges))
	degrees := map[string]int{}
	for _, e := range edges {
		if _, okSrc := nodeMap[e.Source]; !okSrc {
			continue
		}
		if _, okDst := nodeMap[e.Target]; !okDst {
			continue
		}
		filteredEdges = append(filteredEdges, e)
		degrees[e.Source]++
		degrees[e.Target]++
	}
	nodes := make([]GraphNode, 0, len(nodeMap))
	for _, n := range nodeMap {
		n.Degree = degrees[n.ID]
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Path < nodes[j].Path })
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	return nodes, filteredEdges, nil
}

func (d *Database) AIContext(ctx context.Context, notePath string) (map[string]any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	tx, err := d.Reader.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var current ContextNote
	var tags, headings string
	err = tx.QueryRowContext(ctx, `SELECT path,title,summary,summary_short,summary_detail,headings_json,description,doc_type,tags_json FROM notes WHERE path=?`, notePath).
		Scan(&current.Path, &current.Title, &current.Summary, &current.SummaryShort, &current.SummaryDetail, &headings, &current.Description, &current.DocType, &tags)
	if err != nil {
		return nil, err
	}
	if err := decodeContextNoteJSON(current.Path, tags, headings, &current); err != nil {
		return nil, err
	}

	linkIdx, err := d.graphLinkIndexTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	edges, needed, err := focusedEdgesTx(ctx, tx, linkIdx, notePath)
	if err != nil {
		return nil, err
	}

	byID := map[string]ContextNote{notePath: current}
	if len(needed) > 0 {
		paths := make([]string, 0, len(needed))
		for p := range needed {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		const chunkSize = 500
		for start := 0; start < len(paths); start += chunkSize {
			end := start + chunkSize
			if end > len(paths) {
				end = len(paths)
			}
			chunk := paths[start:end]
			args := make([]any, len(chunk))
			for i, p := range chunk {
				args[i] = p
			}
			querySQL := `SELECT path,title,summary,summary_short,summary_detail,headings_json,description,doc_type,tags_json FROM notes WHERE path IN (` + makePlaceholders(len(chunk)) + `)`
			rows, err := tx.QueryContext(ctx, querySQL, args...)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var item ContextNote
				var tagJSON, headingJSON string
				if err := rows.Scan(&item.Path, &item.Title, &item.Summary, &item.SummaryShort, &item.SummaryDetail, &headingJSON, &item.Description, &item.DocType, &tagJSON); err != nil {
					_ = rows.Close()
					return nil, err
				}
				if err := decodeContextNoteJSON(item.Path, tagJSON, headingJSON, &item); err != nil {
					_ = rows.Close()
					return nil, err
				}
				byID[item.Path] = item
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return nil, err
			}
			if err := rows.Close(); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	incoming := []ContextNote{}
	outgoing := []ContextNote{}
	currentRelationships := []GraphEdge{}
	for _, e := range edges {
		if e.Target == notePath {
			if n, ok := byID[e.Source]; ok {
				incoming = append(incoming, n)
			}
		}
		if e.Source == notePath {
			currentRelationships = append(currentRelationships, e)
			if n, ok := byID[e.Target]; ok {
				outgoing = append(outgoing, n)
			}
		}
	}
	truncated := false
	const contextLimit = 30
	if len(incoming) > contextLimit {
		incoming = incoming[:contextLimit]
		truncated = true
	}
	if len(outgoing) > contextLimit {
		outgoing = outgoing[:contextLimit]
		truncated = true
	}
	if len(currentRelationships) > contextLimit {
		currentRelationships = currentRelationships[:contextLimit]
		truncated = true
	}
	return map[string]any{
		"protocol":        "html-vault-context-v1",
		"current":         current,
		"backlinks":       incoming,
		"linkedDocuments": outgoing,
		"relationships":   currentRelationships,
		"truncated":       truncated,
		"contextLimit":    contextLimit,
		"instruction":     "Use summaries, tags, backlinks, and typed relationships to shortlist relevant documents. Read only necessary full HTML. Preserve existing wiki-links and add typed data-relation anchors for meaningful relationships. After writing files, verify links and let the filesystem watcher index them.",
	}, nil
}
