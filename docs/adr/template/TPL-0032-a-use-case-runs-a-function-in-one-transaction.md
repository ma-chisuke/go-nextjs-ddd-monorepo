---
status: accepted
date: 2026-12-10
---

# TPL-0032: A use case runs its database work as a function in one transaction, which runs again after a conflict, and names the reads that may be stale

## Context and Problem Statement

A transaction lives inside one method of an adapter today.
`Store.Update` of Reservation changes the reservation and writes its events to the outbox in one transaction, and the use case knows nothing of it.
That covers one aggregate and its events, and no more.

- A use case cannot put two calls of a store, or calls of two stores, into one transaction.
- Nothing runs a use case again after a conflict. The error goes back to the caller.
- `platform/postgres` opens the pool and has nothing for transactions.

The database has a second gap.
The cluster of prd has a reader (TPL-0016), which takes over when the writer fails.
A service reads one variable, `DATABASE_URL`, and opens one pool to the writer, so the reader costs its price and carries no load.

Both questions meet in one place: where a use case says what belongs together, it also says where a read may go.

How does a use case run several steps in one transaction, what happens after a conflict, and how does a read reach a reader without a use case that breaks when there is none?

## Decision Drivers

- The domain knows no I/O (TPL-0004), and `app` of a context with a domain names no driver of the database.
- A consumer of events and scheduled work have no person who tries again. A conflict that a new try solves must be solved there.
- A new try must never overwrite a change that a person did not see.
- A mistake should fail when the code is compiled or tested, not in production.
- The local system, the tests, and stg have one instance (TPL-0016, TPL-0017). No environment needs a reader to work.
- A read after a write must see the write, and a reader lags behind the writer.

## Considered Options

For the form of a transaction:

- A function that the use case hands to a port, which receives the stores of that transaction
- The transaction in the `context.Context`, which each store looks up
- A transaction inside each method of a store, as today

For where a read goes:

- The writer by default, and a second entry of the same port for reads that may be stale
- Every query that only reads goes to the reader
- The reader stays a standby

## Decision Outcome

Chosen options: "A function that the use case hands to a port" and "The writer by default, and a second entry of the same port", because what belongs to a transaction is then visible in the code and held by the types, and a read is stale only where a use case says that it may be.

The rules are as follows.

**The port.**

- `app` of each context defines a port with two entries. `Run` takes a function and runs it in one transaction on the writer. `ReadStale` takes a function and runs it in a read-only transaction, on the reader when the service has one.
- The function receives the stores of its transaction as an argument. In a context without a domain layer (TPL-0003), it receives the generated queries.
- A store has no pool of its own any more, and none of its methods opens a transaction. The functions that today join steps inside a store, such as `Store.Add` and `Store.Update` of Reservation, become steps of a use case.
- `platform/postgres` holds what every context shares: it begins and ends the transaction, tells the errors apart, and runs the function again. `adapter/postgres` of a context implements the port with it.
- Nothing carries a transaction in a `context.Context`.

**After a conflict.**

- Three kinds of conflict get two answers.
- The client read a version, and the row is at another now. The use case compares the two inside the function and returns the business error, as today. This is never tried again: a new try would overwrite a change that the person did not see.
- The use case read a row inside the function, and another transaction changed it before the write. The store reports it with an error of `platform/postgres`, and the function runs again from its start: read, decide in the domain, write.
- PostgreSQL reports a serialization failure (40001), a deadlock (40P01), or a transaction that is read-only on the pool of the writer (25006, after a failover). The function runs again as well.
- A constraint that refuses a row, such as the overlap of two reservations, is a business error and is not tried again.
- The function runs three times at most, with a short pause that grows and varies. After the last try the conflict is an error of its own. An API answers it with 409 and a problem type of its own, and a worker returns it, so that the event comes again.

**Inside the function.**

- The function touches the database alone. A call of another context, a mail, or a message to a queue would repeat with each try and would hold the transaction open. A use case does such a call before the function, and reads again inside it what the decision rests on.
- The function gives its result back through variables that every try sets anew, and changes nothing else outside itself.
- A function does not start a second transaction.
- The domain events of a try reach the outbox through a store, as envelopes (TPL-0031), so the events of a try that failed are gone with it.
- One exception has a form of its own. A consumer whose effect is outside the database, such as the mail of Notification, records the fact, acts, and commits, in that order. The inbox of `platform` (TPL-0031) offers this as one function, which never runs twice: when it fails, the event comes again.

**Isolation.**

- The level is the default of PostgreSQL, read committed. The version of a row and the constraints of the schema hold the rules of the sample.
- `Run` takes an option for serializable. A use case whose decision rests on rows that it does not write asks for it, or locks those rows. Where the row may not exist yet, it takes a lock that stands for the row: an advisory lock of the transaction, under a key made of the thing that the row would name.

**Reads that may be stale.**

- Every read goes to the writer unless a use case runs it through `ReadStale`. Everything inside `Run` goes to the writer, reads too, so a version that a use case compares always comes from the writer.
- The function of `ReadStale` receives stores that have methods for reading alone, so a write there does not compile.
- `ReadStale` runs its function in a read-only transaction in every environment, so a query that writes fails in a test of a service without a reader as well.
- A read fits `ReadStale` when its answer may lack a change of the last moments. A read that shows a person the result of what they have just done does not.
- The sample runs the list of rooms through it.
- The relay of the outbox and the consumers of events use the writer alone.

**Configuration.**

- A service reads a second variable, `DATABASE_READ_URL`, which is optional. Without it, `ReadStale` uses the pool of the writer.
- The module `database` puts the reader endpoint into the secret of each runtime role, and the unit of a context passes it on to the service as `DATABASE_READ_URL` when the cluster has more than one instance. The keys of the secret do not depend on the count, so a change of the count leaves the secrets and their passwords as they are.
- The pool of the writer accepts a connection to an instance that takes writes alone (`target_session_attrs=read-write`). After a failover, a name that still points to the old writer therefore yields no connection.
- A reader endpoint reaches the writer while the cluster has no reader, and may do so for a short time after a failover. Both are harmless, because `ReadStale` only reads.

### Consequences

- Good, because a use case shows what is one transaction, and can join several stores.
- Good, because a consumer and scheduled work get over a conflict without a person, and a person's stale version is still refused.
- Good, because a write outside a transaction and a write in a stale read do not compile.
- Good, because the reader of prd carries load, and the same code runs where there is none.
- Good, because a failover is one more conflict to the use cases: a try on a new connection.
- Bad, because the sample changes widely: the ports, the stores, the use cases, the fakes in `app/apptest/`, and the consumer of Notification.
- Bad, because a use case that needs another context reads twice: before the call, to know what to ask, and inside the function, to decide.
- Bad, because nothing proves that a function may run twice. The check sees a call of a port in the function itself, not one behind a helper, and a variable that a try leaves changed is found by review.
- Bad, because read committed leaves a use case that decides from rows it does not write to its author. The guide must say when to ask for serializable.
- Bad, because a person can miss in the list of rooms a room that they have just registered, for as long as the reader lags. The template does not measure that lag.
- Bad, because a second pool doubles the connections that a task may open.

### Confirmation

- The tests of `platform/postgres` prove that the function runs again after each error of the list and after no other, three times at most, and that nothing of a failed try is stored.
- The integration tests of Reservation let two changes of one reservation meet, and expect both to be stored when neither carries a version of a client, and one to be refused when both carry the same.
- The fakes of `app/apptest/` run the function as the adapter does, and a test tells one to answer the first try with a conflict.
- A rule of `lint-arch` fails for a call of a port other than the stores inside a function of `Run` or `ReadStale`, for a second `Run` inside one, and for a transaction that an adapter opens outside `platform/postgres`.
- The integration tests run a query that writes through `ReadStale` and expect the error of the database.
- The tests of the module `database` assert that the secret of each runtime role holds the reader endpoint, and that a change of the count of instances does not write the secrets again. The tests of the module `context-service` assert that a service gets `DATABASE_READ_URL` with a reader and not without one.
- No test fails over a cluster. The first failover in stg is done by hand, with the guide for deployment.

## Pros and Cons of the Options

### A function that the use case hands to a port

- Good, because a store outside a transaction cannot be reached, so the mistake does not compile.
- Good, because a new try is the same function again.
- Bad, because each context writes a small port and its two sets of stores.

### The transaction in the `context.Context`

- Good, because the signatures of the stores stay as they are.
- Bad, because a store that gets the wrong context writes outside the transaction, and nothing shows it.
- Bad, because it hides an input, which TPL-0030 refused for the actor for the same reason.

### A transaction inside each method of a store

- Good, because nothing changes.
- Bad, because a use case over two stores has no transaction, and a new try has nothing to repeat.

### The writer by default, and a second entry for reads that may be stale

- Good, because a read is stale only where the code says so.
- Bad, because the reader gets only the load that someone has named.

### Every query that only reads goes to the reader

- Good, because the reader gets the most load.
- Bad, because a read after a write misses the write, and a use case with a version conflicts with itself.

### The reader stays a standby

- Good, because nothing changes.
- Bad, because its price buys the failover alone.

## More Information

- [Aurora endpoints](https://docs.aws.amazon.com/AmazonRDS/latest/AuroraUserGuide/Aurora.Overview.Endpoints.html) and [reader endpoints](https://docs.aws.amazon.com/AmazonRDS/latest/AuroraUserGuide/Aurora.Endpoints.Reader.html): a reader endpoint connects to the primary instance when the cluster has no replica, and may direct connections to the new primary for a short time after a failover. Read on 2026-12-10.
- [Cluster endpoints](https://docs.aws.amazon.com/AmazonRDS/latest/AuroraUserGuide/Aurora.Endpoints.Cluster.html): after a failover, cached DNS information can lead to an instance that is now read-only. Read on 2026-12-10.
- [Fast failover with Amazon Aurora PostgreSQL](https://docs.aws.amazon.com/AmazonRDS/latest/AuroraUserGuide/AuroraPostgreSQL.BestPractices.FastFailover.html): the settings of TCP keepalive that the implementation weighs. Read on 2026-12-10. The pages do not say what happens to a connection that is open during a failover.
- That the driver honors `target_session_attrs` is from memory, and the implementation confirms it.
- TPL-0003 (contexts without a domain layer), TPL-0004 (ports and adapters), TPL-0016 (the cluster), TPL-0031 (the inbox and the envelopes).
- The implementation changes the passages of TPL-0016 that describe the reader, and the guide for an endpoint.
- Since 2026-12-22 the sample uses both remaining forms. The consumer of Reservation handles `RoomRetired` through `HandleFact` of the inbox: the record of the fact and the cancellations are one transaction, which `Run` runs again after a conflict. A booking and a rescheduling decide on a row that may not exist yet, the retirement of the room in Reservation's own table, so they take a shared advisory lock on the room before they read it, and the consumer takes the exclusive lock before it writes the row. Serializable was not chosen there: bookings of one room at the same moment would fail each other without a cause. `lint-arch` checks a function handed to `HandleFact` as it checks one handed to `Run`.
