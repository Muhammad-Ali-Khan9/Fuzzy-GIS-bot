import type { NextConfig } from "next";

const apiOrigin = process.env.API_URL || "http://127.0.0.1:8000";

const nextConfig: NextConfig = {
  experimental: {
    // The local model can take longer than the 30s rewrite default.
    proxyTimeout: 240_000,
  },
  async rewrites() {
    return [
      { source: "/api/:path*", destination: `${apiOrigin}/api/:path*` },
      { source: "/health", destination: `${apiOrigin}/health` },
    ];
  },
};

export default nextConfig;
