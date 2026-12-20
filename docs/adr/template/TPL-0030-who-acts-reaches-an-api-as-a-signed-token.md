---
status: accepted
date: 2026-12-10
---

# TPL-0030: Next.js signs in with OpenID Connect, and tells each API who acts with a token that it signs

## Context and Problem Statement

The template has no notion of who a request comes from.
Every API document says `security: []`, the server accepts every request (`NoopAuthenticationFunc` in `platform/httpserver`), the clients of the frontend take nothing from the request of the browser, and anyone can call a Server Function.
`ARCHITECTURE.md` and the guide for a screen leave sign-in to the project.

Leaving the choice of an identity provider to the project is right, and leaving the seam is not.
A project that adds sign-in must invent how the identity reaches an API on the private network, and the way that comes first to mind, a header such as `X-User-Id` that the API believes, lets every task in the VPC act as anyone.
The seam also decides the contracts, the inputs of the use cases, and where a rule such as "only the organizer cancels" is written, so adding it later changes all of them.

The sample is a service where anyone who has signed up books a room, and it has no tenants.

How does a person sign in, how does an API learn who acts, and where is it decided what that person may do?

## Decision Drivers

- The browser talks to Next.js alone, and the APIs are private (TPL-0014). A task in the VPC must still not be able to act as another person.
- A web task is replaced and scaled at any time. A session must not depend on which task answers.
- A use case is also called without a person: by a consumer of events, and by scheduled work. The rule of who may run it must hold there too.
- The domain knows no I/O (TPL-0004): it takes the time and new ids as values.
- Screens for sign-up, the confirmation of an address, and a forgotten password are where mistakes cost most. The template should not own them.
- The local system and the tests run without an account of AWS (TPL-0017).
- A project must be able to use another identity provider than the one of the sample.
- By default no task has a route to the internet (TPL-0014).

## Considered Options

For how the identity reaches an API:

- Next.js signs a short-lived token for each call, and an API verifies it with the public keys of the issuers that it trusts
- Next.js passes the token of the identity provider on to the API
- A header that names the person, which the API believes because the network is private

For the session:

- An encrypted cookie that holds the session
- A session in a store that every web task reads, with its id in the cookie

For sign-in in AWS:

- The managed login of Amazon Cognito through OpenID Connect, with one NAT gateway
- Screens of the template that call the API of Cognito through a VPC endpoint

## Decision Outcome

Chosen options: "Next.js signs a short-lived token for each call", "An encrypted cookie that holds the session", and "The managed login of Amazon Cognito through OpenID Connect, with one NAT gateway", because together they need no store, bind no API to an identity provider, and leave the screens of sign-in to the provider.

The rules are as follows.

**Sign-in.**

- Next.js is the only client of the identity provider. It signs a person in with the authorization code flow of OpenID Connect and PKCE, against an issuer that the environment names. Nothing in the code names Cognito.
- In AWS the issuer is a user pool of Amazon Cognito with managed login, which Terraform creates. Cognito owns the screens for sign-in, sign-up, the confirmation of the address, and a forgotten password.
- In the local system and in the tests the issuer is a stand-in for an OpenID Connect provider, in a container. AWS Emulator does not serve the endpoints of a user pool domain.
- Next.js verifies the token of the provider once, takes the id of the person (`sub`), the email address, and the groups from it, and drops it. No token of the provider is kept, and none reaches an API.

**Session.**

- The session is a cookie that Next.js encrypts with a key that every web task holds. It carries the id of the person, the email address, the roles, and the end of the session, an hour after sign-in. No task keeps a session in memory, and nothing stores one.
- The cookie is `HttpOnly`, `Secure`, and `SameSite=Lax`. What the flow of sign-in must remember between its two requests is in a cookie of the same kind that lasts minutes.
- A web task accepts two keys at a time, so that a key can be replaced without ending the sessions. Each is a variable of its own: the first seals a session and opens one, and the second, while a key is replaced, opens one and seals none.
- Every Server Function and every page that shows data of a person reads the session through one function of `src/lib/`, which sends a person without a session to sign in.

**From Next.js to an API.**

- For each call of an API, Next.js signs a token (a JWT) with a private key that the web tasks alone hold: the issuer `web`, the audience (the context), the id of the person, the email address of the person, the roles, and an end one minute ahead. Signing needs no network, so nothing caches a token.
- An API document declares the token as its security scheme. `platform/httpserver` verifies the signature, the audience, and the end against the public keys of the issuers that the API document names as its callers (TPL-0033), and answers 401 otherwise. The issuers are `web` and each context that calls the API. An identity provider joins the list when an API is opened to clients outside.
- The algorithm is asymmetric, so that a service that can verify a token cannot make one. It is ES256, which a key in AWS KMS can sign with too, should a product move its keys there.
- The keys are secrets of the environment. The module `keys`, a unit of its own, makes them from the generations that `env.hcl` lists, and no key enters the state of Terraform (TPL-0016). The module `web` takes a map of secrets, from the name of a variable to an ARN, and passes them to its tasks. The module `context-service` takes such a map for each process, so that a process that neither signs nor verifies gets no key.
- One variable holds one key, because a secret of the environment becomes one variable of a task. An API reads one public key of each issuer, and a second one while that key is replaced, and accepts a token that either verifies. No process starts, the web server included, with a variable that holds more than one key, with a second key and no first, or with a variable of the earlier form. The web server reads every setting of the session, of the sign-in, and of the token at its start, and ends with one line of a log under a wrong or a missing one, as an API does: a task that could answer only errors then never takes a request.

**From one context to another.**

- A context that calls the API of another context signs a token itself, with a private key that its tasks alone hold: the issuer is the name of the calling context, the audience the context that it calls, and the end one minute ahead. The token names no person: the API sees a process of the calling context.
- The API that is called names the calling context among the issuers that it trusts, with its public keys, and the name of an issuer says whether it speaks for people, as `web` does, or is a process of a context. The sample shows one such call: Reservation asks Facility about a room, as the issuer `reservation`.
- A context does not pass the token of a person on. That token names another audience, and a consumer of events and scheduled work have none.

**Who may do what.**

- A use case takes the actor as a field of its input. The handler builds it from the verified token. No use case and no domain reads the actor from `context.Context`.
- An actor is a person, with an id, an email address, and roles, or a process of a context, for a consumer of events and for scheduled work.
- Whether the actor may run the use case at all needs the role alone, and each use case decides it at its start, before it loads anything. The API document states the role of each operation as well; the use case is what holds it.
- Whether the actor may act on one object needs the state of that object, and is a rule of the domain, which takes the actor as a value as it takes the time. The type of the actor is defined in the domain of each context.
- A refusal of either kind answers 403, with a problem type of its own.
- The sample shows three rules. Only staff registers a room, by role. Only the organizer reschedules or cancels a reservation, by the object. Staff may cancel the reservation of another person, by both. The organizer of a booking is the person who signed in, and no longer a field of the request. A reservation holds the id of that person and the email address at the time of the booking; an answer of the API shows the id alone, so that a person does not read the addresses of the others.

**Outside the sample.**

- Tenants are not built in. A guide names where a product adds one: a claim of the token, a field of the actor, and a column of each table.
- Whether an event carries the actor is decided with the envelope of events.

**The way out in AWS.**

- The endpoints of a user pool domain are not reachable through AWS PrivateLink, and a user pool with a domain cannot be used through a VPC endpoint at all. So both environments get one NAT gateway (`nat_gateways = "single"`).
- The security group of the web tasks allows HTTPS to the internet. The security groups of the contexts stay as they are and allow no address outside the VPC.

### Consequences

- Good, because a web task holds nothing between two requests: any task answers any request, and replacing a task ends no session.
- Good, because an API verifies a token with a key from its configuration and calls no one, so it depends on no identity provider and needs no way out.
- Good, because a task in the VPC that is not a web task cannot act as a person.
- Good, because the rules of who may do what are functions that a test calls, and they hold for a call from an event as for one from HTTP.
- Good, because a project changes its identity provider with configuration, and the local system needs no AWS.
- Bad, because a session cannot be ended from the server before its hour is over. A product that must lock a person out at once needs a list of ended sessions, which the template does not have.
- Bad, because a stolen cookie works until it ends.
- Bad, because the web tasks hold a signing key: whoever reads it acts as anyone toward every API. The key needs a procedure for its replacement: [Replace a key](../../guides/replace-a-key.md).
- Bad, because each context that calls another holds a signing key as well, and the API that it calls one more set of public keys: one more secret to keep and to replace for each such call.
- Bad, because a NAT gateway costs by the hour in both environments, also while stg has no tasks: about 49 dollars a month for each in ap-northeast-1 before any data: 0.062 dollars an hour for the gateway and 0.005 for its public address, from the price list of AWS as it was on 2026-12-20.
- Bad, because the private subnets now have a route to the internet. That a context cannot reach it rests on its security group alone, where it used to rest on the missing route as well.
- Bad, because the change is wide: the contracts, the inputs of the use cases, the screens, and the tests of both sample APIs.
- Bad, because roles change only when a person signs in again.
- Bad, because the email address of a person travels in every token, also to an API that does not use it.

### Confirmation

- A rule of `lint-arch` fails for a use case whose input has no actor, and for a package of the domain or of the use cases that reads an actor from a context.
- `lint-contracts` fails for an operation without the security scheme, except those that the document marks as open.
- The tests of `platform/httpserver` prove that a request is refused without a token, with a token that has ended, with one for another audience, with one signed by an unknown key, and with one whose algorithm is not allowed.
- The unit tests of the sample contexts call each rule of authorization, and the API tests show the 401 and the 403.
- A scenario in a browser signs in through the stand-in, books a room, and shows that another person cannot cancel the booking.
- The tests of the modules assert that the security group of a context allows no address outside the VPC, with the NAT gateway in place.
- No check sees that a Server Function reads the session. A rule of ESLint for that is to be tried; until it exists, review confirms it.

## Pros and Cons of the Options

### Next.js signs a short-lived token for each call

- Good, because the cookie stays small: it holds a few values and no token.
- Good, because the same check serves a call for a person and a call of a process, and an identity provider is one more issuer when an API opens to the outside.
- Bad, because the web tasks become an issuer with a key to keep.

### Next.js passes the token of the identity provider on to the API

- Good, because it is the common way, and nothing new is signed.
- Bad, because the tokens of a provider do not fit into one cookie, so a store or a split cookie follows.
- Bad, because every API must fetch the keys of the provider, and so needs a way out and depends on the provider.
- Bad, because a consumer of events and scheduled work have no such token.

### A header that names the person

- Good, because it is one line.
- Bad, because every task in the VPC, and everything that reaches one, acts as anyone.

### An encrypted cookie that holds the session

- Good, because it needs no store and no stickiness of the load balancer.
- Bad, because the server cannot end it.

### A session in a store that every web task reads

- Good, because a session can be ended at once, and can hold much.
- Bad, because it adds a store to both environments and to the local system, and a call to it to every request.

### The managed login of Amazon Cognito through OpenID Connect, with one NAT gateway

- Good, because Cognito owns the screens and the mails of sign-up.
- Good, because the code speaks OpenID Connect and nothing else.
- Bad, because of the NAT gateway and the route that it opens.

### Screens of the template that call the API of Cognito through a VPC endpoint

- Good, because no task needs a way out.
- Bad, because the template would own the screens where mistakes cost most.
- Bad, because the code would be bound to Cognito, and the stand-in of the local system would have to be Cognito as well.

## More Information

- [Amazon Cognito user pools and AWS PrivateLink](https://docs.aws.amazon.com/cognito/latest/developerguide/vpc-interface-endpoints.html): which operations an interface endpoint serves, and that a user pool with a domain is not compatible with one. Read on 2026-12-10.
- That AWS Emulator does not serve the endpoints of a user pool domain is a report of its users ([issue 63](https://github.com/aws/aws-emulator/issues/63)), read on 2026-12-10, and no statement of its documentation.
- The rule for a call from one context to another was added on 2026-12-18, when the implementation met the call from Reservation to Facility, which the first text had not covered. Not chosen: passing the token of the person on, for the reasons that the rule names; and leaving the reading operations of Facility open, which would have shown no way for a call that must be protected, where a header that names the caller or a secret that every context shares comes first to mind.
- The list of issuers was a variable of each service at first. Since 2026-12-18 it is the list of callers in the API document, which `make gen` writes into the code of the API, as TPL-0033 decides; the kind of an issuer follows from its name.
- The email address in the token and the organizer as an id were added on 2026-12-18, when the implementation met the mails of Notification: Reservation needs the address of the organizer, and the token named the id and the roles alone. Not chosen: a field of the request that web fills in from the session, because an API would take the address of a person from a place that no signature covers; and telling people apart by the address, without an id, because a person whose address changes would lose their reservations. A reservation from before sign-in has no organizer id: the column allows none, no one reschedules such a reservation, and staff alone cancels it.
- [Add tenants](../../guides/add-tenants.md) names where a product adds a tenant, and what to decide in each place.
- Until 2026-12-20 one variable held one or two keys: `SESSION_KEYS`, with a comma between two secrets, and `API_TOKEN_PUBLIC_KEYS_<ISSUER>`, with two keys in one PEM. On 2026-12-19 the owner decided that Terraform makes the keys of an environment as ephemeral values and writes each into a secret of its own, as TPL-0016 does for a password. Terraform cannot read such a value back and join it to another, so each key has a variable of its own: `SESSION_KEY_1`, `SESSION_KEY_2`, `API_TOKEN_PUBLIC_KEY_1_<ISSUER>`, and `API_TOKEN_PUBLIC_KEY_2_<ISSUER>`. The module `keys` was built on 2026-12-20; until then the rule gave `context-service` one map of secrets for all its tasks, and a relay or a worker would have got the keys of its API.
- The libraries are chosen with the implementation, by TPL-0023. The candidates on 2026-12-10: `openid-client` and `jose` for Next.js, `golang-jwt/jwt` for Go, and `mock-oauth2-server` as the stand-in.
- [OpenID Connect Core 1.0](https://openid.net/specs/openid-connect-core-1_0.html), [RFC 7636](https://www.rfc-editor.org/rfc/rfc7636) (PKCE), [RFC 7519](https://www.rfc-editor.org/rfc/rfc7519) (JWT), and [RFC 8725](https://www.rfc-editor.org/rfc/rfc8725) (best practices for JWT).
- TPL-0004 (the domain knows no I/O), TPL-0014 (private APIs and one public entry), TPL-0017 (the local system).
