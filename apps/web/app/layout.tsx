import type { Metadata } from "next";
import "./globals.css";
import { Analytics } from "@vercel/analytics/react";
import { SpeedInsights } from "@vercel/speed-insights/next";
import { Providers } from "@/components/providers";
import { SkipToMainContent } from "@/components/a11y/skip-to-main";
import { resolveMetadataBase } from "@/lib/metadata-base";

const siteName = "MyContextProtocol";
const description = "Hosted MCP endpoint for SKILL.md repos";

export const metadata: Metadata = {
  metadataBase: resolveMetadataBase(),
  title: {
    default: siteName,
    template: `%s · ${siteName}`,
  },
  description,
  icons: {
    icon: [
      { url: "/icon.svg", type: "image/svg+xml" },
      { url: "/favicon.ico", sizes: "any" },
    ],
    apple: "/apple-touch-icon.png",
  },
  openGraph: {
    title: siteName,
    description,
    siteName,
    type: "website",
    locale: "en_US",
    url: "/",
  },
  twitter: {
    card: "summary_large_image",
    title: siteName,
    description,
  },
};

export default function RootLayout({
  children,
}: Readonly<{
  children: React.ReactNode;
}>) {
  return (
    <html lang="en" suppressHydrationWarning>
      <body className="antialiased">
        <SkipToMainContent />
        <Providers>{children}</Providers>
        <Analytics />
        <SpeedInsights />
      </body>
    </html>
  );
}
