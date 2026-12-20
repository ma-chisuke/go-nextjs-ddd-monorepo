// The keys that seal and open what the server keeps in a cookie (TPL-0030).
// A secret of the session (settings.ts) is a string that Terraform or Secrets
// Manager can make, or a readable sentence on a machine of development, not a
// key: the key of AES-256-GCM is derived from it with HKDF-SHA-256. Each
// purpose has a key of its own, so that what was sealed for one purpose never
// opens as another, such as the state of a sign-in as a session.

/** What a key seals: the session, or the state of a sign-in between its two requests. */
export type Purpose = "session" | "sign-in";

const encoder = new TextEncoder();

/** The key of 256 bits for one purpose, derived from a secret with HKDF-SHA-256. */
export async function deriveKey(secret: string, purpose: Purpose): Promise<Uint8Array> {
  const material = await crypto.subtle.importKey("raw", encoder.encode(secret), "HKDF", false, [
    "deriveBits",
  ]);
  const bits = await crypto.subtle.deriveBits(
    { name: "HKDF", hash: "SHA-256", salt: new Uint8Array(), info: encoder.encode(purpose) },
    material,
    256,
  );
  return new Uint8Array(bits);
}
