"use client";

import * as React from "react";
import {
  BookOpen,
  Copy,
  Download,
  ExternalLink,
  FileUp,
  Loader2,
  Plus,
  Quote,
  Search,
  Trash2,
  Upload,
} from "lucide-react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import {
  addResearchAnnotation,
  addResearchCitation,
  createResearchPaper,
  deleteResearchAnnotation,
  deleteResearchCitation,
  deleteResearchPaper,
  exportResearchReferences,
  getResearchBibliography,
  getResearchPaper,
  importResearchReferences,
  listResearch,
  lookupResearchDOI,
  updateResearchPaper,
  uploadResearchPDF,
} from "@/lib/api";
import type {
  Annotation,
  Citation,
  ReadingStatus,
  ReferenceFormat,
  ReferenceImportReport,
  ResearchPaper,
  ResearchPaperInput,
} from "@/lib/types";
import { cn } from "@/lib/utils";

export interface ResearchDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  doiLookupEnabled: boolean;
  onInsertCitation?: (text: string) => void;
  onPapersChange?: (papers: ResearchPaper[]) => void;
}

interface PaperFormState {
  title: string;
  authors: string;
  publication: string;
  publishedAt: string;
  doi: string;
  url: string;
  citeKey: string;
  entryType: string;
  readingStatus: ReadingStatus;
  keywords: string;
  abstract: string;
  personalNotes: string;
}

const EMPTY_FORM: PaperFormState = {
  title: "",
  authors: "",
  publication: "",
  publishedAt: "",
  doi: "",
  url: "",
  citeKey: "",
  entryType: "article",
  readingStatus: "unread",
  keywords: "",
  abstract: "",
  personalNotes: "",
};

function toFormState(paper: ResearchPaper): PaperFormState {
  return {
    title: paper.title ?? "",
    authors: (paper.authors ?? []).join(", "),
    publication: paper.publication ?? "",
    publishedAt: paper.publishedAt ?? "",
    doi: paper.doi ?? "",
    url: paper.url ?? "",
    citeKey: paper.citeKey ?? "",
    entryType: paper.entryType ?? "article",
    readingStatus: paper.readingStatus ?? "unread",
    keywords: (paper.keywords ?? []).join(", "),
    abstract: paper.abstract ?? "",
    personalNotes: paper.personalNotes ?? "",
  };
}

function splitList(raw: string): string[] {
  return raw
    .split(",")
    .map((item) => item.trim())
    .filter(Boolean);
}

function safeExternalUrl(raw: string): string | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;
  try {
    const parsed = new URL(trimmed);
    if (parsed.protocol === "http:" || parsed.protocol === "https:") {
      return parsed.toString();
    }
    return null;
  } catch {
    return null;
  }
}

function triggerDownload(filename: string, content: string, mimeType: string) {
  const blob = new Blob([content], { type: mimeType });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function formatPlainReference(paper: ResearchPaper): string {
  const authors = paper.authors.length > 0 ? `${paper.authors.join(", ")}. ` : "";
  const year = paper.publishedAt ? `(${paper.publishedAt.slice(0, 4)}). ` : "";
  const pub = paper.publication ? `${paper.publication}. ` : "";
  const doi = paper.doi ? `DOI: ${paper.doi}` : "";
  return `${authors}${year}${paper.title}. ${pub}${doi}`.trim();
}

export function ResearchDialog({
  open,
  onOpenChange,
  doiLookupEnabled,
  onInsertCitation,
  onPapersChange,
}: ResearchDialogProps) {
  const [papers, setPapers] = React.useState<ResearchPaper[]>([]);
  const [loadingList, setLoadingList] = React.useState(false);
  const [searchQuery, setSearchQuery] = React.useState("");
  const [statusFilter, setStatusFilter] = React.useState<"all" | ReadingStatus>("all");
  const [selectedId, setSelectedId] = React.useState<number | null>(null);
  const [creatingNew, setCreatingNew] = React.useState(false);
  const [activeTab, setActiveTab] = React.useState("details");

  const [form, setForm] = React.useState<PaperFormState>(EMPTY_FORM);
  const [citations, setCitations] = React.useState<Citation[]>([]);
  const [annotations, setAnnotations] = React.useState<Annotation[]>([]);
  const [loadingDetail, setLoadingDetail] = React.useState(false);
  const [showOriginalRecord, setShowOriginalRecord] = React.useState(false);

  const [saving, setSaving] = React.useState(false);
  const [deleting, setDeleting] = React.useState(false);
  const [confirmDelete, setConfirmDelete] = React.useState(false);
  const [lookingUpDoi, setLookingUpDoi] = React.useState(false);
  const [doiInput, setDoiInput] = React.useState("");
  const [uploadingPdf, setUploadingPdf] = React.useState(false);

  const [newCitationText, setNewCitationText] = React.useState("");
  const [newCitationLocator, setNewCitationLocator] = React.useState("");
  const [newCitedPaperId, setNewCitedPaperId] = React.useState<string>("none");
  const [citationBusy, setCitationBusy] = React.useState(false);

  const [newAnnotationPage, setNewAnnotationPage] = React.useState("1");
  const [newAnnotationQuote, setNewAnnotationQuote] = React.useState("");
  const [newAnnotationNote, setNewAnnotationNote] = React.useState("");
  const [annotationBusy, setAnnotationBusy] = React.useState(false);

  const [importFormat, setImportFormat] = React.useState<ReferenceFormat>("bibtex");
  const [importText, setImportText] = React.useState("");
  const [importing, setImporting] = React.useState(false);
  const [importReport, setImportReport] = React.useState<ReferenceImportReport | null>(null);
  const [bibStyle, setBibStyle] = React.useState<"apa" | "ieee" | "plain">("apa");
  const [bibOutput, setBibOutput] = React.useState("");
  const [bibBusy, setBibBusy] = React.useState(false);
  const [exportBusy, setExportBusy] = React.useState(false);

  const [error, setError] = React.useState("");
  const pdfInputRef = React.useRef<HTMLInputElement | null>(null);
  const refFileInputRef = React.useRef<HTMLInputElement | null>(null);

  const loadPapers = React.useCallback(async () => {
    setLoadingList(true);
    setError("");
    try {
      const resp = await listResearch();
      const items = resp.items ?? [];
      setPapers(items);
      onPapersChange?.(items);
      return items;
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load research library.");
      return [];
    } finally {
      setLoadingList(false);
    }
  }, [onPapersChange]);

  React.useEffect(() => {
    if (!open) return;
    setError("");
    setConfirmDelete(false);
    void loadPapers().then((items) => {
      if (items.length > 0 && selectedId === null && !creatingNew) {
        setSelectedId(items[0]!.id);
      }
    });
    // Only reload on dialog open.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const selectedPaper = React.useMemo(
    () => (creatingNew ? null : papers.find((paper) => paper.id === selectedId) ?? null),
    [papers, selectedId, creatingNew],
  );

  React.useEffect(() => {
    if (!open) return;
    setConfirmDelete(false);
    setShowOriginalRecord(false);
    setNewCitationText("");
    setNewCitationLocator("");
    setNewCitedPaperId("none");
    setNewAnnotationPage("1");
    setNewAnnotationQuote("");
    setNewAnnotationNote("");
    if (creatingNew) {
      setForm(EMPTY_FORM);
      setCitations([]);
      setAnnotations([]);
      return;
    }
    if (!selectedId) {
      setForm(EMPTY_FORM);
      setCitations([]);
      setAnnotations([]);
      return;
    }
    let cancelled = false;
    setLoadingDetail(true);
    getResearchPaper(selectedId)
      .then((detail) => {
        if (cancelled) return;
        setForm(toFormState(detail.paper));
        setCitations(detail.citations ?? []);
        setAnnotations(detail.annotations ?? []);
        setPapers((prev) =>
          prev.map((item) => (item.id === detail.paper.id ? detail.paper : item)),
        );
      })
      .catch((err) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : "Failed to load paper details.");
        }
      })
      .finally(() => {
        if (!cancelled) setLoadingDetail(false);
      });
    return () => {
      cancelled = true;
    };
  }, [open, selectedId, creatingNew]);

  const filteredPapers = React.useMemo(() => {
    const q = searchQuery.trim().toLowerCase();
    return papers.filter((paper) => {
      if (statusFilter !== "all" && paper.readingStatus !== statusFilter) return false;
      if (!q) return true;
      return (
        paper.title.toLowerCase().includes(q) ||
        paper.authors.some((a) => a.toLowerCase().includes(q)) ||
        (paper.doi ?? "").toLowerCase().includes(q) ||
        (paper.citeKey ?? "").toLowerCase().includes(q) ||
        (paper.publication ?? "").toLowerCase().includes(q) ||
        paper.keywords.some((k) => k.toLowerCase().includes(q))
      );
    });
  }, [papers, searchQuery, statusFilter]);

  const handleSavePaper = async (event: React.FormEvent) => {
    event.preventDefault();
    if (saving) return;
    if (!form.title.trim()) {
      setError("Paper title is required.");
      return;
    }
    if (form.url.trim() && !safeExternalUrl(form.url)) {
      setError("URL must start with http:// or https://.");
      return;
    }

    const payload: ResearchPaperInput = {
      title: form.title.trim(),
      authors: splitList(form.authors),
      publication: form.publication.trim(),
      publishedAt: form.publishedAt.trim(),
      doi: form.doi.trim(),
      url: form.url.trim(),
      citeKey: form.citeKey.trim(),
      entryType: form.entryType.trim(),
      readingStatus: form.readingStatus,
      keywords: splitList(form.keywords),
      abstract: form.abstract.trim(),
      personalNotes: form.personalNotes.trim(),
    };

    setSaving(true);
    setError("");
    try {
      if (creatingNew || !selectedPaper) {
        const created = await createResearchPaper(payload);
        await loadPapers();
        setCreatingNew(false);
        setSelectedId(created.id);
        toast.success("Added paper to library.");
      } else {
        const updated = await updateResearchPaper(selectedPaper.id, payload);
        setPapers((prev) => {
          const next = prev.map((item) => (item.id === updated.id ? updated : item));
          onPapersChange?.(next);
          return next;
        });
        setForm(toFormState(updated));
        toast.success("Saved paper changes.");
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to save paper.";
      setError(msg);
      toast.error(msg);
    } finally {
      setSaving(false);
    }
  };

  const handleDeletePaper = async () => {
    if (!selectedPaper || deleting) return;
    setDeleting(true);
    setError("");
    try {
      await deleteResearchPaper(selectedPaper.id);
      const remaining = await loadPapers();
      setConfirmDelete(false);
      setSelectedId(remaining[0]?.id ?? null);
      toast.success("Deleted paper.");
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to delete paper.";
      setError(msg);
      toast.error(msg);
    } finally {
      setDeleting(false);
    }
  };

  const handleDoiLookup = async () => {
    if (!doiLookupEnabled || lookingUpDoi) return;
    const trimmed = doiInput.trim();
    if (!trimmed) {
      setError("Enter a DOI to look up.");
      return;
    }
    setLookingUpDoi(true);
    setError("");
    try {
      const result = await lookupResearchDOI(trimmed);
      await loadPapers();
      setCreatingNew(false);
      setSelectedId(result.paper.id);
      setActiveTab("details");
      setDoiInput("");
      toast.success(
        result.duplicate ? "Paper already exists in library." : "Imported paper from DOI.",
      );
    } catch (err) {
      const msg = err instanceof Error ? err.message : "DOI lookup failed.";
      setError(msg);
      toast.error(msg);
    } finally {
      setLookingUpDoi(false);
    }
  };

  const handlePdfUpload = async (file: File) => {
    if (!selectedPaper || uploadingPdf) return;
    setUploadingPdf(true);
    setError("");
    try {
      const updated = await uploadResearchPDF(selectedPaper.id, file);
      setPapers((prev) => {
        const next = prev.map((item) => (item.id === updated.id ? updated : item));
        onPapersChange?.(next);
        return next;
      });
      toast.success("Uploaded PDF attachment.");
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to upload PDF.";
      setError(msg);
      toast.error(msg);
    } finally {
      setUploadingPdf(false);
    }
  };

  const handleAddCitation = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!selectedPaper || citationBusy || !newCitationText.trim()) return;
    setCitationBusy(true);
    setError("");
    try {
      const created = await addResearchCitation(selectedPaper.id, {
        citationText: newCitationText.trim(),
        locator: newCitationLocator.trim() || undefined,
        citedPaperId: newCitedPaperId !== "none" ? Number(newCitedPaperId) : undefined,
      });
      setCitations((prev) => [...prev, created]);
      setNewCitationText("");
      setNewCitationLocator("");
      setNewCitedPaperId("none");
      toast.success("Added citation.");
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to add citation.";
      setError(msg);
      toast.error(msg);
    } finally {
      setCitationBusy(false);
    }
  };

  const handleDeleteCitation = async (citationId: number) => {
    if (!selectedPaper || citationBusy) return;
    setCitationBusy(true);
    try {
      await deleteResearchCitation(selectedPaper.id, citationId);
      setCitations((prev) => prev.filter((item) => item.id !== citationId));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Failed to delete citation.");
    } finally {
      setCitationBusy(false);
    }
  };

  const handleAddAnnotation = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!selectedPaper || annotationBusy || !newAnnotationNote.trim()) return;
    setAnnotationBusy(true);
    setError("");
    try {
      const pageNum = Math.max(1, Number.parseInt(newAnnotationPage, 10) || 1);
      const created = await addResearchAnnotation(selectedPaper.id, {
        page: pageNum,
        quote: newAnnotationQuote.trim() || undefined,
        note: newAnnotationNote.trim(),
      });
      setAnnotations((prev) => [...prev, created]);
      setNewAnnotationPage("1");
      setNewAnnotationQuote("");
      setNewAnnotationNote("");
      toast.success("Added annotation.");
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Failed to add annotation.";
      setError(msg);
      toast.error(msg);
    } finally {
      setAnnotationBusy(false);
    }
  };

  const handleDeleteAnnotation = async (annotationId: number) => {
    if (!selectedPaper || annotationBusy) return;
    setAnnotationBusy(true);
    try {
      await deleteResearchAnnotation(selectedPaper.id, annotationId);
      setAnnotations((prev) => prev.filter((item) => item.id !== annotationId));
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Failed to delete annotation.");
    } finally {
      setAnnotationBusy(false);
    }
  };

  const handleImportReferences = async () => {
    if (importing || !importText.trim()) return;
    setImporting(true);
    setError("");
    try {
      const report = await importResearchReferences(importText, importFormat);
      setImportReport(report);
      await loadPapers();
      toast.success(`Imported ${report.imported.length} reference(s).`);
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Reference import failed.";
      setError(msg);
      toast.error(msg);
    } finally {
      setImporting(false);
    }
  };

  const handleExportReferences = async (format: ReferenceFormat) => {
    if (exportBusy) return;
    setExportBusy(true);
    try {
      const ids = selectedPaper ? [selectedPaper.id] : undefined;
      const content = await exportResearchReferences(format, ids);
      const ext = format === "bibtex" ? "bib" : "ris";
      triggerDownload(`sefirot-references.${ext}`, content, "text/plain;charset=utf-8");
      toast.success(`Exported ${format.toUpperCase()}.`);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : "Export failed.");
    } finally {
      setExportBusy(false);
    }
  };

  const handleGenerateBibliography = async () => {
    if (bibBusy) return;
    setBibBusy(true);
    setError("");
    try {
      const ids = filteredPapers.map((p) => p.id);
      if (bibStyle === "plain") {
        setBibOutput(filteredPapers.map(formatPlainReference).join("\n\n"));
      } else {
        const text = await getResearchBibliography(bibStyle, ids);
        setBibOutput(text);
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : "Bibliography generation failed.";
      setError(msg);
      toast.error(msg);
    } finally {
      setBibBusy(false);
    }
  };

  const safePaperUrl = safeExternalUrl(form.url);
  const mutating = saving || deleting || uploadingPdf || importing;

  return (
    <Dialog open={open} onOpenChange={(next) => !mutating && onOpenChange(next)}>
      <DialogContent className="flex h-[86dvh] max-w-6xl flex-col">
        <DialogHeader>
          <DialogTitle className="inline-flex items-center gap-2">
            <BookOpen className="h-4 w-4 text-[var(--brass)]" />
            Research Library
          </DialogTitle>
          <DialogDescription>
            Manage papers, citations, annotations, BibTeX/RIS references, PDF attachments, and
            one-click note citations.
          </DialogDescription>
        </DialogHeader>

        <div className="grid min-h-0 min-w-0 flex-1 grid-cols-1 grid-rows-[minmax(180px,38%)_minmax(0,1fr)] divide-y divide-[var(--line)] overflow-hidden md:grid-cols-[310px_minmax(0,1fr)] md:grid-rows-1 md:divide-x md:divide-y-0">
          <div className="flex min-h-0 min-w-0 flex-col bg-[var(--paper)]">
            <div className="space-y-2 border-b border-[var(--line)] p-2.5">
              <div className="flex items-center gap-1.5">
                <div className="relative flex-1">
                  <Search className="pointer-events-none absolute left-2 top-2 h-3.5 w-3.5 text-[var(--muted-foreground)]" />
                  <Input
                    value={searchQuery}
                    disabled={mutating}
                    onChange={(event) => setSearchQuery(event.target.value)}
                    placeholder="Filter title, author, DOI..."
                    aria-label="Filter papers"
                    className="h-7 pl-7 text-[11px]"
                  />
                </div>
                <Button
                  size="sm"
                  disabled={mutating}
                  onClick={() => {
                    setCreatingNew(true);
                    setSelectedId(null);
                    setActiveTab("details");
                  }}
                  className="h-7 px-2"
                >
                  <Plus className="h-3.5 w-3.5" />
                  New
                </Button>
              </div>

              <div className="flex items-center gap-1.5">
                <Select
                  value={statusFilter}
                  disabled={mutating}
                  onValueChange={(value) => setStatusFilter(value as "all" | ReadingStatus)}
                >
                  <SelectTrigger className="h-7 w-full text-[11px]" aria-label="Filter by reading status">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="all">All statuses</SelectItem>
                    <SelectItem value="unread">Unread</SelectItem>
                    <SelectItem value="reading">Reading</SelectItem>
                    <SelectItem value="read">Read</SelectItem>
                    <SelectItem value="archived">Archived</SelectItem>
                  </SelectContent>
                </Select>
                <span className="shrink-0 text-[10px] tabular-nums text-[var(--muted-foreground)]">
                  {filteredPapers.length}/{papers.length}
                </span>
              </div>

              <div className="flex items-center gap-1.5">
                <Input
                  value={doiInput}
                  disabled={!doiLookupEnabled || lookingUpDoi || mutating}
                  onChange={(event) => setDoiInput(event.target.value)}
                  placeholder={doiLookupEnabled ? "10.1000/xyz123" : "DOI lookup disabled"}
                  aria-label="DOI lookup"
                  className="h-7 font-mono text-[11px]"
                />
                <Button
                  variant="outline"
                  size="sm"
                  disabled={!doiLookupEnabled || lookingUpDoi || mutating || !doiInput.trim()}
                  onClick={() => void handleDoiLookup()}
                  className="h-7 shrink-0 px-2 text-[11px]"
                  title={
                    doiLookupEnabled
                      ? "Look up metadata via Crossref"
                      : "Enable DOI lookup in settings to query Crossref"
                  }
                >
                  {lookingUpDoi ? <Loader2 className="h-3 w-3 animate-spin" /> : "DOI"}
                </Button>
              </div>
            </div>

            <div className="min-h-0 flex-1 overflow-y-auto">
              {loadingList && papers.length === 0 ? (
                <div className="flex items-center justify-center gap-2 py-8 text-xs text-[var(--muted-foreground)]">
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  Loading library...
                </div>
              ) : filteredPapers.length === 0 ? (
                <div className="px-3 py-8 text-center text-xs text-[var(--muted-foreground)]">
                  No papers match this filter.
                </div>
              ) : (
                <ul className="divide-y divide-[var(--line)]">
                  {filteredPapers.map((paper) => {
                    const active = !creatingNew && paper.id === selectedId;
                    return (
                      <li key={paper.id}>
                        <button
                          type="button"
                          disabled={mutating}
                          onClick={() => {
                            setCreatingNew(false);
                            setSelectedId(paper.id);
                          }}
                          className={cn(
                            "flex w-full flex-col gap-1 px-3 py-2.5 text-left transition-colors hover:bg-[var(--hover-bg)] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-[var(--ring)] disabled:pointer-events-none disabled:opacity-50",
                            active && "bg-[var(--brass-soft)]",
                          )}
                        >
                          <div className="line-clamp-2 text-xs font-medium text-[var(--ink)]">
                            {paper.title}
                          </div>
                          {paper.authors.length > 0 && (
                            <div className="truncate text-[11px] text-[var(--muted-foreground)]">
                              {paper.authors.join(", ")}
                            </div>
                          )}
                          <div className="flex flex-wrap items-center gap-1 pt-0.5">
                            <Badge variant="outline" className="text-[9px]">
                              {paper.readingStatus}
                            </Badge>
                            {paper.citeKey && (
                              <span className="font-mono text-[10px] text-[var(--brass)]">
                                {paper.citeKey}
                              </span>
                            )}
                            <span className="ml-auto text-[9px] text-[var(--muted-foreground)]">
                              {paper.metadataOrigin}
                            </span>
                          </div>
                        </button>
                      </li>
                    );
                  })}
                </ul>
              )}
            </div>
          </div>

          <div className="flex min-h-0 min-w-0 flex-col bg-[var(--paper-raised)]">
            <Tabs value={activeTab} onValueChange={setActiveTab} className="flex min-h-0 flex-1 flex-col">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--line)] px-3 py-2">
                <TabsList className="h-7 max-w-full overflow-x-auto">
                  <TabsTrigger value="details" className="h-6 px-2.5 text-[11px]">
                    Details
                  </TabsTrigger>
                  <TabsTrigger value="citations" disabled={!selectedPaper} className="h-6 px-2.5 text-[11px]">
                    Citations ({citations.length})
                  </TabsTrigger>
                  <TabsTrigger value="annotations" disabled={!selectedPaper} className="h-6 px-2.5 text-[11px]">
                    Annotations ({annotations.length})
                  </TabsTrigger>
                  <TabsTrigger value="transfer" className="h-6 px-2.5 text-[11px]">
                    Import / Export
                  </TabsTrigger>
                </TabsList>

                {selectedPaper && onInsertCitation && (
                  <div className="flex items-center gap-1.5">
                    <Button
                      variant="outline"
                      size="sm"
                      className="h-7"
                      onClick={() => {
                        const key = selectedPaper.citeKey?.trim() || String(selectedPaper.id);
                        onInsertCitation(`\\cite{${key}}`);
                        toast.success(`Inserted \\cite{${key}}`);
                      }}
                    >
                      <Quote className="h-3 w-3" />
                      Insert citation
                    </Button>
                    <Button
                      variant="ghost"
                      size="sm"
                      className="h-7"
                      onClick={() => {
                        onInsertCitation(formatPlainReference(selectedPaper));
                        toast.success("Inserted formatted reference.");
                      }}
                    >
                      Insert ref
                    </Button>
                  </div>
                )}
              </div>

              {error && (
                <div
                  role="alert"
                  className="border-b border-[var(--destructive)]/40 bg-[var(--destructive)]/10 px-3 py-1.5 text-[11px] text-[var(--destructive)]"
                >
                  {error}
                </div>
              )}

              <TabsContent value="details" className="mt-0 min-h-0 flex-1 overflow-y-auto p-4">
                {!selectedPaper && !creatingNew ? (
                  <div className="py-12 text-center text-xs text-[var(--muted-foreground)]">
                    Select a paper from the left list, or click New to add one.
                  </div>
                ) : loadingDetail ? (
                  <div className="flex items-center justify-center gap-2 py-12 text-xs text-[var(--muted-foreground)]">
                    <Loader2 className="h-4 w-4 animate-spin" />
                    Loading paper...
                  </div>
                ) : (
                  <form className="space-y-3" onSubmit={handleSavePaper}>
                    {selectedPaper && (
                      <div className="flex flex-wrap items-center justify-between gap-2 rounded-sm border border-[var(--line)] bg-[var(--paper)] px-3 py-2 text-[11px]">
                        <div className="flex flex-wrap items-center gap-2">
                          <Badge variant="brass">{selectedPaper.metadataOrigin}</Badge>
                          {selectedPaper.sourceFile && (
                            <span className="font-mono text-[10px] text-[var(--muted-foreground)]">
                              PDF: {selectedPaper.sourceFile}
                            </span>
                          )}
                        </div>
                        <div className="flex items-center gap-1.5">
                          <input
                            ref={pdfInputRef}
                            type="file"
                            accept="application/pdf,.pdf"
                            className="hidden"
                            onChange={(event) => {
                              const file = event.target.files?.[0];
                              if (file) void handlePdfUpload(file);
                              event.target.value = "";
                            }}
                          />
                          <Button
                            variant="outline"
                            size="sm"
                            disabled={uploadingPdf}
                            onClick={() => pdfInputRef.current?.click()}
                            className="h-6 text-[11px]"
                          >
                            {uploadingPdf ? (
                              <Loader2 className="h-3 w-3 animate-spin" />
                            ) : (
                              <Upload className="h-3 w-3" />
                            )}
                            Upload PDF
                          </Button>
                          {selectedPaper.sourceRecord && (
                            <Button
                              variant="ghost"
                              size="sm"
                              onClick={() => setShowOriginalRecord((prev) => !prev)}
                              className="h-6 text-[11px]"
                            >
                              {showOriginalRecord ? "Hide record" : "Original record"}
                            </Button>
                          )}
                        </div>
                      </div>
                    )}

                    {showOriginalRecord && selectedPaper?.sourceRecord && (
                      <pre className="max-h-40 overflow-auto whitespace-pre-wrap rounded-sm border border-[var(--line)] bg-[var(--paper)] p-2.5 font-mono text-[10px] text-[var(--ink)]">
                        {selectedPaper.sourceRecord}
                      </pre>
                    )}

                    <div className="space-y-1">
                      <Label htmlFor="rp-title">Title</Label>
                      <Input
                        id="rp-title"
                        value={form.title}
                        onChange={(e) => setForm((f) => ({ ...f, title: e.target.value }))}
                        required
                      />
                    </div>

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <div className="space-y-1">
                        <Label htmlFor="rp-authors">Authors (comma-separated)</Label>
                        <Input
                          id="rp-authors"
                          value={form.authors}
                          onChange={(e) => setForm((f) => ({ ...f, authors: e.target.value }))}
                        />
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor="rp-status">Reading status</Label>
                        <Select
                          value={form.readingStatus}
                          onValueChange={(value) =>
                            setForm((f) => ({ ...f, readingStatus: value as ReadingStatus }))
                          }
                        >
                          <SelectTrigger id="rp-status" className="w-full">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="unread">Unread</SelectItem>
                            <SelectItem value="reading">Reading</SelectItem>
                            <SelectItem value="read">Read</SelectItem>
                            <SelectItem value="archived">Archived</SelectItem>
                          </SelectContent>
                        </Select>
                      </div>
                    </div>

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                      <div className="space-y-1 sm:col-span-2">
                        <Label htmlFor="rp-publication">Publication</Label>
                        <Input
                          id="rp-publication"
                          value={form.publication}
                          onChange={(e) => setForm((f) => ({ ...f, publication: e.target.value }))}
                        />
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor="rp-date">Published date</Label>
                        <Input
                          id="rp-date"
                          value={form.publishedAt}
                          onChange={(e) => setForm((f) => ({ ...f, publishedAt: e.target.value }))}
                          placeholder="2024-06"
                        />
                      </div>
                    </div>

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                      <div className="space-y-1">
                        <Label htmlFor="rp-citekey">Cite key</Label>
                        <Input
                          id="rp-citekey"
                          value={form.citeKey}
                          onChange={(e) => setForm((f) => ({ ...f, citeKey: e.target.value }))}
                          className="font-mono"
                        />
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor="rp-doi">DOI</Label>
                        <Input
                          id="rp-doi"
                          value={form.doi}
                          onChange={(e) => setForm((f) => ({ ...f, doi: e.target.value }))}
                          className="font-mono"
                        />
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor="rp-entrytype">Entry type</Label>
                        <Input
                          id="rp-entrytype"
                          value={form.entryType}
                          onChange={(e) => setForm((f) => ({ ...f, entryType: e.target.value }))}
                          placeholder="article"
                        />
                      </div>
                    </div>

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                      <div className="space-y-1">
                        <Label htmlFor="rp-url" className="inline-flex items-center gap-1.5">
                          URL
                          {safePaperUrl && (
                            <a
                              href={safePaperUrl}
                              target="_blank"
                              rel="noopener noreferrer"
                              className="inline-flex items-center gap-0.5 text-[10px] text-[var(--brass)] hover:underline"
                            >
                              Open
                              <ExternalLink className="h-2.5 w-2.5" />
                            </a>
                          )}
                        </Label>
                        <Input
                          id="rp-url"
                          value={form.url}
                          onChange={(e) => setForm((f) => ({ ...f, url: e.target.value }))}
                          placeholder="https://..."
                        />
                      </div>
                      <div className="space-y-1">
                        <Label htmlFor="rp-keywords">Keywords (comma-separated)</Label>
                        <Input
                          id="rp-keywords"
                          value={form.keywords}
                          onChange={(e) => setForm((f) => ({ ...f, keywords: e.target.value }))}
                        />
                      </div>
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="rp-abstract">Abstract</Label>
                      <Textarea
                        id="rp-abstract"
                        value={form.abstract}
                        onChange={(e) => setForm((f) => ({ ...f, abstract: e.target.value }))}
                        className="min-h-[84px]"
                      />
                    </div>

                    <div className="space-y-1">
                      <Label htmlFor="rp-notes">Personal notes</Label>
                      <Textarea
                        id="rp-notes"
                        value={form.personalNotes}
                        onChange={(e) => setForm((f) => ({ ...f, personalNotes: e.target.value }))}
                        className="min-h-[84px]"
                      />
                    </div>

                    <div className="flex flex-wrap items-center justify-between gap-2 pt-2">
                      <div>
                        {selectedPaper &&
                          (confirmDelete ? (
                            <div className="flex items-center gap-1.5">
                              <Button
                                variant="destructive"
                                size="sm"
                                disabled={deleting}
                                onClick={() => void handleDeletePaper()}
                              >
                                {deleting ? "Deleting..." : "Confirm delete"}
                              </Button>
                              <Button
                                variant="ghost"
                                size="sm"
                                disabled={deleting}
                                onClick={() => setConfirmDelete(false)}
                              >
                                Cancel
                              </Button>
                            </div>
                          ) : (
                            <Button
                              variant="ghost"
                              size="sm"
                              disabled={deleting || saving}
                              onClick={() => setConfirmDelete(true)}
                              className="text-[var(--destructive)] hover:text-[var(--destructive)]"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                              Delete paper
                            </Button>
                          ))}
                      </div>
                      <Button type="submit" size="sm" disabled={saving}>
                        {saving ? "Saving..." : creatingNew ? "Create paper" : "Save changes"}
                      </Button>
                    </div>
                  </form>
                )}
              </TabsContent>

              <TabsContent value="citations" className="mt-0 min-h-0 flex-1 overflow-y-auto p-4">
                {selectedPaper && (
                  <div className="space-y-4">
                    <form onSubmit={handleAddCitation} className="space-y-2.5 rounded-md border border-[var(--line)] bg-[var(--paper)] p-3">
                      <div className="text-xs font-medium text-[var(--ink)]">Add citation</div>
                      <Textarea
                        value={newCitationText}
                        onChange={(e) => setNewCitationText(e.target.value)}
                        placeholder="Citation text..."
                        className="min-h-[60px]"
                      />
                      <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                        <Input
                          value={newCitationLocator}
                          onChange={(e) => setNewCitationLocator(e.target.value)}
                          placeholder="Locator (e.g. p. 42, Eq. 3)"
                        />
                        <Select value={newCitedPaperId} onValueChange={setNewCitedPaperId}>
                          <SelectTrigger className="w-full">
                            <SelectValue placeholder="Linked paper (optional)" />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="none">No linked paper</SelectItem>
                            {papers
                              .filter((p) => p.id !== selectedPaper.id)
                              .map((p) => (
                                <SelectItem key={p.id} value={String(p.id)}>
                                  {p.title}
                                </SelectItem>
                              ))}
                          </SelectContent>
                        </Select>
                      </div>
                      <div className="flex justify-end">
                        <Button type="submit" size="sm" disabled={citationBusy || !newCitationText.trim()}>
                          Add citation
                        </Button>
                      </div>
                    </form>

                    {citations.length === 0 ? (
                      <p className="py-6 text-center text-xs text-[var(--muted-foreground)]">
                        No citations recorded for this paper.
                      </p>
                    ) : (
                      <ul className="space-y-2">
                        {citations.map((cit) => (
                          <li
                            key={cit.id}
                            className="flex items-start justify-between gap-2 rounded-sm border border-[var(--line)] bg-[var(--paper)] p-2.5 text-xs"
                          >
                            <div className="min-w-0 flex-1 space-y-1">
                              <p className="whitespace-pre-wrap text-[var(--ink)]">{cit.citationText}</p>
                              <div className="flex items-center gap-2 text-[10px] text-[var(--muted-foreground)]">
                                {cit.locator && <span>Locator: {cit.locator}</span>}
                                <Badge variant="secondary">{cit.origin}</Badge>
                              </div>
                            </div>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              disabled={citationBusy}
                              aria-label="Delete citation"
                              onClick={() => void handleDeleteCitation(cit.id)}
                              className="text-[var(--destructive)] hover:text-[var(--destructive)]"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </Button>
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                )}
              </TabsContent>

              <TabsContent value="annotations" className="mt-0 min-h-0 flex-1 overflow-y-auto p-4">
                {selectedPaper && (
                  <div className="space-y-4">
                    <form onSubmit={handleAddAnnotation} className="space-y-2.5 rounded-md border border-[var(--line)] bg-[var(--paper)] p-3">
                      <div className="text-xs font-medium text-[var(--ink)]">Add annotation</div>
                      <div className="grid grid-cols-[90px_1fr] gap-2">
                        <Input
                          type="number"
                          min={1}
                          value={newAnnotationPage}
                          onChange={(e) => setNewAnnotationPage(e.target.value)}
                          placeholder="Page"
                          aria-label="Page number"
                        />
                        <Input
                          value={newAnnotationQuote}
                          onChange={(e) => setNewAnnotationQuote(e.target.value)}
                          placeholder="Quoted excerpt (optional)"
                        />
                      </div>
                      <Textarea
                        value={newAnnotationNote}
                        onChange={(e) => setNewAnnotationNote(e.target.value)}
                        placeholder="Your annotation note..."
                        className="min-h-[60px]"
                      />
                      <div className="flex justify-end">
                        <Button type="submit" size="sm" disabled={annotationBusy || !newAnnotationNote.trim()}>
                          Add annotation
                        </Button>
                      </div>
                    </form>

                    {annotations.length === 0 ? (
                      <p className="py-6 text-center text-xs text-[var(--muted-foreground)]">
                        No annotations recorded for this paper.
                      </p>
                    ) : (
                      <ul className="space-y-2">
                        {annotations.map((ann) => (
                          <li
                            key={ann.id}
                            className="flex items-start justify-between gap-2 rounded-sm border border-[var(--line)] bg-[var(--paper)] p-2.5 text-xs"
                          >
                            <div className="min-w-0 flex-1 space-y-1">
                              <div className="flex items-center gap-2">
                                <Badge variant="outline">p. {ann.page}</Badge>
                                <Badge variant="secondary">{ann.origin}</Badge>
                              </div>
                              {ann.quote && (
                                <blockquote className="border-l-2 border-[var(--brass)] pl-2 italic text-[var(--muted-foreground)]">
                                  {ann.quote}
                                </blockquote>
                              )}
                              <p className="whitespace-pre-wrap text-[var(--ink)]">{ann.note}</p>
                            </div>
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              disabled={annotationBusy}
                              aria-label="Delete annotation"
                              onClick={() => void handleDeleteAnnotation(ann.id)}
                              className="text-[var(--destructive)] hover:text-[var(--destructive)]"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </Button>
                          </li>
                        ))}
                      </ul>
                    )}
                  </div>
                )}
              </TabsContent>

              <TabsContent value="transfer" className="mt-0 min-h-0 flex-1 overflow-y-auto p-4 space-y-4">
                <section className="space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="text-xs font-medium text-[var(--ink)]">Import BibTeX or RIS</div>
                    <div className="flex items-center gap-1.5">
                      <Select
                        value={importFormat}
                        onValueChange={(value) => setImportFormat(value as ReferenceFormat)}
                      >
                        <SelectTrigger className="h-7 w-[100px] text-[11px]">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="bibtex">BibTeX</SelectItem>
                          <SelectItem value="ris">RIS</SelectItem>
                        </SelectContent>
                      </Select>
                      <input
                        ref={refFileInputRef}
                        type="file"
                        accept=".bib,.ris,.txt"
                        className="hidden"
                        onChange={(event) => {
                          const file = event.target.files?.[0];
                          if (!file) return;
                          if (file.name.toLowerCase().endsWith(".ris")) setImportFormat("ris");
                          else if (file.name.toLowerCase().endsWith(".bib")) setImportFormat("bibtex");
                          file
                            .text()
                            .then((text) => setImportText(text))
                            .catch((err) => {
                              const msg =
                                err instanceof Error ? err.message : "Could not read reference file.";
                              setError(msg);
                              toast.error(msg);
                            });
                          event.target.value = "";
                        }}
                      />
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-7"
                        onClick={() => refFileInputRef.current?.click()}
                      >
                        <FileUp className="h-3 w-3" />
                        Load file
                      </Button>
                    </div>
                  </div>
                  <Textarea
                    value={importText}
                    onChange={(e) => setImportText(e.target.value)}
                    placeholder="Paste @article{...} or TY  - JOUR ... records here"
                    className="min-h-[110px] font-mono text-[11px]"
                  />
                  <div className="flex justify-end">
                    <Button
                      size="sm"
                      disabled={importing || !importText.trim()}
                      onClick={() => void handleImportReferences()}
                    >
                      {importing ? "Importing..." : "Import references"}
                    </Button>
                  </div>

                  {importReport && (
                    <div className="space-y-1 rounded-sm border border-[var(--line)] bg-[var(--paper)] p-2.5 text-[11px]">
                      <div>
                        Imported: {importReport.imported.length} · Duplicates:{" "}
                        {importReport.duplicates.length} · Errors: {importReport.errors.length}
                      </div>
                      {importReport.errors.length > 0 && (
                        <ul className="space-y-0.5 font-mono text-[10px] text-[var(--destructive)]">
                          {importReport.errors.map((item, idx) => (
                            <li key={idx}>{item}</li>
                          ))}
                        </ul>
                      )}
                    </div>
                  )}
                </section>

                <Separator />

                <section className="space-y-2">
                  <div className="text-xs font-medium text-[var(--ink)]">
                    Export {selectedPaper ? "selected paper" : "entire library"}
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={exportBusy || papers.length === 0}
                      onClick={() => void handleExportReferences("bibtex")}
                    >
                      <Download className="h-3 w-3" />
                      Export BibTeX (.bib)
                    </Button>
                    <Button
                      variant="outline"
                      size="sm"
                      disabled={exportBusy || papers.length === 0}
                      onClick={() => void handleExportReferences("ris")}
                    >
                      <Download className="h-3 w-3" />
                      Export RIS (.ris)
                    </Button>
                  </div>
                </section>

                <Separator />

                <section className="space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="text-xs font-medium text-[var(--ink)]">Bibliography formatter</div>
                    <div className="flex items-center gap-1.5">
                      <Select
                        value={bibStyle}
                        onValueChange={(value) => setBibStyle(value as "apa" | "ieee" | "plain")}
                      >
                        <SelectTrigger className="h-7 w-[100px] text-[11px]">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="apa">APA</SelectItem>
                          <SelectItem value="ieee">IEEE</SelectItem>
                          <SelectItem value="plain">Plain</SelectItem>
                        </SelectContent>
                      </Select>
                      <Button
                        size="sm"
                        disabled={bibBusy || filteredPapers.length === 0}
                        onClick={() => void handleGenerateBibliography()}
                        className="h-7"
                      >
                        {bibBusy ? "Formatting..." : "Format"}
                      </Button>
                    </div>
                  </div>
                  {bibOutput && (
                    <div className="space-y-2">
                      <pre className="max-h-48 overflow-auto whitespace-pre-wrap rounded-sm border border-[var(--line)] bg-[var(--paper)] p-2.5 font-serif text-xs leading-relaxed text-[var(--ink)]">
                        {bibOutput}
                      </pre>
                      <div className="flex flex-wrap items-center gap-2">
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={async () => {
                            try {
                              await navigator.clipboard.writeText(bibOutput);
                              toast.success("Copied bibliography.");
                            } catch (err) {
                              toast.error(
                                err instanceof Error ? err.message : "Clipboard copy failed.",
                              );
                            }
                          }}
                        >
                          <Copy className="h-3 w-3" />
                          Copy
                        </Button>
                        {onInsertCitation && (
                          <Button
                            variant="secondary"
                            size="sm"
                            onClick={() => {
                              onInsertCitation(`\n## References\n\n${bibOutput}\n`);
                              toast.success("Inserted bibliography into note.");
                            }}
                          >
                            Insert into note
                          </Button>
                        )}
                      </div>
                    </div>
                  )}
                </section>
              </TabsContent>
            </Tabs>
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" size="sm" disabled={mutating} onClick={() => onOpenChange(false)}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
