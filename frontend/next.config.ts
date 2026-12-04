import type { NextConfig } from "next";

const isDev = process.env.NODE_ENV !== "production";
const devBackend = process.env.SEFIROT_DEV_BACKEND || "http://127.0.0.1:8080";

const nextConfig: NextConfig = {
  outputFileTracingRoot: process.cwd(),
  ...(isDev ? {} : { output: "export" }),
  trailingSlash: false,
  images: { unoptimized: true },
  ...(isDev
    ? {
        async headers() {
          return [
            {
              source: "/vendor/:path*",
              headers: [{ key: "Access-Control-Allow-Origin", value: "*" }],
            },
          ];
        },
        async rewrites() {
          return [
            { source: "/api/:path*", destination: `${devBackend}/api/:path*` },
            {
              source: "/vault-assets/:path*",
              destination: `${devBackend}/vault-assets/:path*`,
            },
          ];
        },
      }
    : {}),
};

export default nextConfig;
