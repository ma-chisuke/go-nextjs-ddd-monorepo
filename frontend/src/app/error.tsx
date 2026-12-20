"use client";

import { UnexpectedError } from "@/lib/components/unexpected-error";

// A failure that no screen expects, such as a bug. An API that fails is not
// one: every screen shows the problem of the API where it happens.
export default function ErrorPage({ error, retry }: { error: unknown; retry: () => void }) {
  return <UnexpectedError error={error} retry={retry} />;
}
