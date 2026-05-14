import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // Keep Turbopack rooted in the frontend project when running the dev server.
  turbopack: {
    root: process.cwd(),
  },
  // Proxy browser API calls to the Go backend during local development.
  async rewrites() {
    const apiUrl = process.env.API_URL ?? "http://localhost:8080";

    return [
      {
        source: "/api/v1/:path*",
        destination: `${apiUrl}/api/v1/:path*`,
      },
      {
        source: "/health",
        destination: `${apiUrl}/health`,
      },
    ];
  },
};

export default nextConfig;
