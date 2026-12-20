/**
 * The id that a person quotes when they ask for help about a failure: the id
 * of the trace of a problem, or the digest of an error that no screen
 * expects. Every screen that shows a failure shows its id with this, in the
 * same words. The people who run the service find the lines of the log, and
 * from them the trace, by the id (docs/guides/observe.md).
 */
export function IdToQuote({ id }: { id: string }) {
  return (
    <p className="id-to-quote">
      If you ask for help, quote this id: <code>{id}</code>
    </p>
  );
}
