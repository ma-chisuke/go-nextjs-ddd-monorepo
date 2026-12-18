# Problems

When a request fails, an API of this repository answers with a problem in the form of RFC 9457 (`application/problem+json`).
The `type` member of a problem is a URI that leads to a page in this directory.
The page says what the problem means and what a client can do about it.

Every problem also carries the member `trace_id`, the id of the trace of the request: 32 hexadecimal characters in lower case, such as `4bf92f3577b34da6a3ce929d0e0e4736`.
Each line that the services logged about the request carries the same id in its field `trace_id`, so a person who reports a problem quotes the id, and the people who run the service find the request by it (TPL-0035).

Every kind of problem that the code can answer with has a page here, and a test fails when one is missing (TPL-0008).
