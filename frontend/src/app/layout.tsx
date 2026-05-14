import type { Metadata } from "next";
import "./globals.css";

// Metadata controls the document title and description for the app route.
export const metadata: Metadata = {
  title: "To-Do List",
  description: "A Next.js frontend for the Pure Go to-do API",
};

// RootLayout wraps every page and loads the global stylesheet.
export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en">
      <body>{children}</body>
    </html>
  );
}
