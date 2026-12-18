import type { Metadata } from "next";
import Link from "next/link";
import { Suspense, type ReactNode } from "react";

import { SignedIn } from "@/lib/session/signed-in";

import "./globals.css";

export const metadata: Metadata = {
  title: { default: "Room booking", template: "%s · Room booking" },
  description: "Book a room: the sample of go-nextjs-ddd-monorepo.",
};

export default function RootLayout({ children }: { children: ReactNode }) {
  return (
    <html lang="en">
      <body>
        <header className="site-header">
          <Link href="/" className="site-name">
            Room booking
          </Link>
          {/* The session belongs to the request: it streams in after the static shell. */}
          <Suspense fallback={null}>
            <SignedIn />
          </Suspense>
        </header>
        <main>{children}</main>
      </body>
    </html>
  );
}
