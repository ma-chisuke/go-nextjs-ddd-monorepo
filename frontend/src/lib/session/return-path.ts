// Where a person goes after signing in: the page that they asked for, which
// the sign-in carries as a parameter of its URL. Anyone can write that URL,
// so the path is accepted only when it leads to a page of this site; a
// redirect to another site would lend the sign-in of this one to a link of
// an attacker.

// An origin that no request has, to read a path against.
const base = "http://return.invalid";

/**
 * The path to return to after signing in: `asked` when it is a path of this
 * site, with its query, and "/" otherwise. A path of this site starts with
 * one "/", not with "//" or "/\", and names no scheme and no host. The URL as
 * a browser reads it decides, because a browser also drops tabs and line
 * breaks, so that "/\t/example.com" leads to the host example.com.
 */
export function returnPath(asked: string | null | undefined): string {
  if (!asked?.startsWith("/")) {
    return "/";
  }
  const url = URL.parse(asked, base);
  return url?.origin === base ? url.pathname + url.search + url.hash : "/";
}
