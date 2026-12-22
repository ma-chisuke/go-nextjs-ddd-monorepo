---
status: accepted
date: 2026-12-10
---

# TPL-0033: An API names its callers, a caller names the operations that it uses, and a synchronous call goes one step deep

## Context and Problem Statement

TPL-0005 decided that contexts work together through APIs and events, and TPL-0014 made the APIs private.
Neither says who may call whom, and a review of the architecture on 2026-12-06 found what follows from that.

- Every task is in one security group that allows port 8080 from itself, and every service is a client of Service Connect. The public web server and a relay can call every operation of every API.
- The VPC endpoints have no policy, so a task can reach a bucket of Amazon S3 in another account. That the private subnets have no way out holds in name only.
- The client that a context generates from the API document of another holds every operation. A change to any operation of Facility changes the code and the image of Reservation.
- No rule says when a context calls another and when it keeps a copy that events feed. With more contexts, chains of calls multiply the delays and the failures.
- The edges between the contexts are in no one place.

One team owns every context of a project, so no part of this is about the borders between teams.

Who may call an API, what does a caller depend on, and when does a context call another instead of keeping a copy?

## Decision Drivers

- A task that is taken over should reach as little as possible. The web tasks are the ones that the internet reaches.
- TPL-0030 lets an API trust the tokens of the issuers that its configuration names. That list and the rules of the network should say the same.
- What must agree in several places is written in one, and a machine checks what it can (TPL-0020).
- A failing context does not stop another where that can be avoided (TPL-0014).
- A change to an operation that a caller does not use should not change the caller.
- The local system has no security groups (TPL-0017), and a rule should still fail there when it is broken.

## Considered Options

For who may call an API:

- The API document names its callers, and the network and the list of trusted issuers are generated from it
- An input of the unit of each context, written by hand, and a check
- One security group for all tasks, as today

For what a caller depends on:

- A client with the operations that the caller lists
- A client with every operation, as today

For how deep a synchronous call goes:

- One step: a context that another context calls does not call a context itself
- No limit, with timeouts

## Decision Outcome

Chosen options: "The API document names its callers", "A client with the operations that the caller lists", and "One step", because the permission is then one line that the network and the tokens both follow, a caller changes only with what it uses, and a request waits for one other context at most.

The rules are as follows.

**Callers.**

- The API document of a context names who may call it: `web`, and other contexts. A context or the web server that the document does not name does not reach the API.
- `make gen` writes that list where the infrastructure and the services read it. Nobody writes it by hand in a second place.
- In AWS, each context has a security group of its own, which its API, its relay, and its worker share, and the web tasks have theirs (TPL-0030). The API of a context accepts port 8080 from the groups of its callers and from no other.
- Everywhere, the list is the list of issuers whose tokens the API trusts (TPL-0030). So a call from a context that the document does not name is refused in the local system and in the tests as well, with 401.
- A context that calls another signs its own tokens, as the issuer of its name, with a key of its own. The API that it calls sees the process of that context as the actor. The person on whose request the call happens does not travel with it.
- In the sample, Facility names `web` and `reservation`, Reservation names `web`, and Notification has no API.

**VPC endpoints.**

- Every interface endpoint and the gateway endpoint of Amazon S3 get a policy that allows the principals and the resources of the own account alone.
- The policy of the gateway endpoint also allows reading the bucket from which Amazon ECR serves the layers of an image, which belongs to AWS.

**What a caller depends on.**

- The configuration of a generated client lists the operations that the caller uses, and the client holds those alone.
- The frontend lists the operations that it calls in the same way, in one list for each API.
- An operation that no list names and that is not open to clients outside may be removed.

**A call or a copy.**

- A context calls another synchronously when its decision needs the value of this moment, and it accepts that it cannot decide while the other is down.
- A context keeps a copy that events feed when it must work while the other is down, or when the value changes seldom and a value that is a moment old does no harm.
- A context that is called answers a failure of its own. A context that calls sets a timeout that is shorter than that of the request it serves, does not repeat the call within that request, and answers 503 with a problem type of its own when the other does not answer.
- A context that another context calls does not call a context itself. The web server is not a context in this rule, so a request of a screen goes through at most two APIs in a row.
- A need for a second step is met by a copy, or by a decision record of the project.
- The sample shows both. Reservation asks Facility for the capacity and the opening hours of a room at each booking. Facility publishes the retirement of a room (TPL-0031), and Reservation keeps the retired rooms, so that it refuses a booking of a room that Facility retired after it answered.

**The map.**

- `make gen` writes one document of the edges between the contexts: who calls which operations, and who receives which versions of which events (TPL-0031). Its sources are the lists of the clients and the AsyncAPI documents.
- The template has no CODEOWNERS by context. A guide says where a project with more than one team adds it.

### Consequences

- Good, because the web tasks reach the APIs that the screens use and nothing else, and a relay or a worker reaches what its context may call.
- Good, because the network and the tokens follow one line, and the local system refuses what AWS would refuse.
- Good, because a task cannot carry data to a bucket of another account through the endpoints.
- Good, because a change to an operation touches the callers that use it, and a machine can say who they are.
- Good, because a request depends on one other context at most, so the delays and the failures of calls do not multiply.
- Bad, because each context that calls another holds a signing key, with the duties of TPL-0030: whoever reads it acts as that context.
- Bad, because the inputs of the modules `context-service` and `web` change, and the rules for port 8080 move from the group that every task joins to the groups of the callers. No group is replaced. An environment that has applied the modules refuses the calls between its contexts from the apply of `platform` until the apply of the units of the callers. This happens before 1.0.0 for that reason.
- Bad, because the limit of one step binds a design. A context that outgrows it keeps a copy, with the lag and the code that a copy brings.
- Bad, because the sample grows by an event of Facility and by a table of Notification.
- Bad, because the policies of the endpoints are proven only where a VPC exists. The local system has none.
- Bad, because the traffic between the tasks is still plain HTTP (TPL-0014). The token says who calls, and nothing hides what is said.

### Confirmation

- `lint-contracts` fails for an API document without a list of callers.
- A check of `make check` fails when a context or the frontend has a client of an API whose document does not name it, and when a document names a caller that has no client.
- A check of `make check` fails when the generated lists and the generated map differ from what `make gen` writes.
- A rule of `lint-arch` fails for a context that has a client of another context while the document of its own API names a context as a caller.
- The API tests call an operation with a token of an issuer that the document does not name, and expect 401.
- The tests of the modules assert that the unit of a caller creates the rules for port 8080 of its own calls alone, and that each endpoint has a policy that names the account. The rehearsal compares the rules that the units of an environment applied with the generated lists (`rehearse/callers`), and `test-infra-callers` tries that comparison on wrong rules.
- The first apply to stg proves the policies of the endpoints: a task pulls its image, writes its log, reads its secret, and publishes an event.

## Pros and Cons of the Options

### The API document names its callers

- Good, because the contract of an API says who it is for, next to what it offers.
- Good, because one line drives the network and the tokens.
- Bad, because a new caller changes the document of the API that it calls.

### An input of the unit of each context, written by hand

- Good, because the rule sits where the security group is made.
- Bad, because the local system and the list of issuers need the same list again.

### One security group for all tasks

- Good, because nothing changes.
- Bad, because whoever takes over one task reaches every API.

### A client with the operations that the caller lists

- Good, because the caller is rebuilt only for what it uses.
- Good, because the lists are the map.
- Bad, because a caller that starts to use an operation adds a line before it can call.

### A client with every operation

- Good, because nothing is listed.
- Bad, because every change of an API rebuilds every caller, and nobody knows which operation is still used.

### One step

- Good, because the longest wait and the chance of a failure are those of one call.
- Bad, because some designs must change to fit.

### No limit, with timeouts

- Good, because every design fits.
- Bad, because the timeouts of a chain must nest, and one slow context makes every context before it slow.

## More Information

- The first text had three points from memory, and the implementation confirmed each against its documentation: oapi-codegen restricts a client to named operations with `include-operation-ids`; the endpoint policies use the condition keys `aws:PrincipalAccount` and `aws:ResourceAccount`; and Amazon ECR serves the layers of an image from the bucket `prod-<region>-starport-layer-bucket`.
- TPL-0005 (APIs and events between contexts), TPL-0014 (private APIs and the endpoints), TPL-0030 (tokens and issuers), TPL-0031 (events of a context without a domain layer, and subscriptions).
- The implementation changes the passages of TPL-0005 and TPL-0014 that describe the clients and the security group, and the guide for a context.
- On 2026-12-19 three sentences were aligned with what was built: the frontend has one list of operations for each API, not one for each feature; the inputs of `context-service` and `web` changed, not those of `platform`, and no security group is replaced; and the rehearsal, besides the tests of the modules, holds the rules for port 8080.
- On 2026-12-23 the sentence on the sample was aligned with what was built (#149). The first text named a copy that was never built: the names of the rooms in Notification, fed by an event of the registration. The sample's copy is the retired rooms in Reservation, fed by `RoomRetired`, next to the call of `getRoom` for the same fact; the guide [Depend on another context](../../guides/depend-on-a-context.md) says why both.
