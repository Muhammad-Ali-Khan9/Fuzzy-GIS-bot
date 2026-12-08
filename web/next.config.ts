import type { NextConfig } from "next";

const apiOrigin = process.env.API_URL || "http://127.0.0.1:8000";

const nextConfig: NextConfig = {
  experimental: {
    // The local model can take longer than the 30s rewrite default.
    proxyTimeout: 240_000,
  },
  webpack(config) {
    config.module.rules.push({
      test: /\.svg$/i,
      type: "asset/resource",
    });
    return config;
  },
  async headers() {
    return [
      {
        source: "/:path*",
        headers: [
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "X-Frame-Options", value: "DENY" },
          { key: "Referrer-Policy", value: "strict-origin-when-cross-origin" },
          {
            key: "Content-Security-Policy",
            value: [
              "default-src 'self'",
              "base-uri 'self'",
              "object-src 'none'",
              "frame-ancestors 'none'",
              "form-action 'self'",
              "img-src 'self' data: blob: http: https:",
              "font-src 'self' data:",
              "style-src 'self' 'unsafe-inline'",
              // Next.js dev tooling needs unsafe-eval; keep inline for MapLibre/CSS-in-JS.
              "script-src 'self' 'unsafe-eval' 'unsafe-inline'",
              "connect-src 'self' http://127.0.0.1:3000 http://127.0.0.1:3001 http://127.0.0.1:8000 http://127.0.0.1:8081 http://localhost:3000 http://localhost:3001 http://localhost:8000 http://localhost:8081 ws://127.0.0.1:3001 ws://localhost:3001 https://tiles.openfreemap.org",
              "worker-src 'self' blob:",
            ].join("; "),
          },
        ],
      },
    ];
  },
  async rewrites() {
    return [
      { source: "/api/:path*", destination: `${apiOrigin}/api/:path*` },
      { source: "/health", destination: `${apiOrigin}/health` },
    ];
  },
};

export default nextConfig;
