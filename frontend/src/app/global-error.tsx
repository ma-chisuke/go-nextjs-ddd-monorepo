"use client";

import { UnexpectedError } from "@/lib/components/unexpected-error";

import "./globals.css";

// A failure of the root layout itself, such as of the part of the header
// that names the person who signed in, which app/error.tsx cannot catch:
// error.tsx renders inside that layout. This replaces the whole document,
// so it brings its own html, body, styles, and title.
export default function GlobalError({ error, retry }: { error: unknown; retry: () => void }) {
  return (
    <html lang="en">
      <body>
        <title>Something went wrong · Room booking</title>
        <main>
          <UnexpectedError error={error} retry={retry} />
        </main>
      </body>
    </html>
  );
}
