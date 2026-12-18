# Add tenants

The template has no tenants: every person who signs in uses the same data.
A product that serves several organizations, each with data that the others must not see, adds the tenant in the three places that TPL-0030 names: a claim of the token, a field of the actor, and a column of each table. The claim comes from the session, so this guide begins there.
This guide says where each place is and what to decide in it. The template builds none of it, and no check holds it: tests of the product and review do.

## Decide first

- **What a tenant is**, in the words of the business: a company, a team, a site. Add the word to the glossary of each context that uses it.
- **Whether a person belongs to one tenant or to several.** This guide assumes one tenant for a session. A person of several tenants chooses one at sign-in, and signs in again to change it.
- **Whether a role holds in one tenant or in all.** A role of the token then means the role in the tenant of the token. A role across tenants, such as the support of the product, is a role of its own name.
- **How the data is separated.** This guide describes one database with a column in each table, which fits TPL-0009. A database for each tenant is another decision, with its own record.

## 1. The session

The identity provider says to which tenant a person belongs, in a claim of the ID token.
The frontend reads it at sign-in, next to the roles, and keeps it in the session: the person of `frontend/src/lib/session/` gets the tenant as a field, and a variable of the environment names the claim, as `OIDC_ROLES_CLAIM` does for the roles.
A person whose token names no tenant does not sign in.
The tenant never comes from the address of a page, from a form, or from a header: the provider alone says it.

## 2. The token

The token that the frontend signs for each call of an API carries the tenant in a claim, next to the id of the person (`frontend/src/lib/api/token.ts`).
`backend/internal/platform/apitoken` gives it to the handlers as a field of the caller, and refuses a token of a person without it, as it refuses one without the email address.
A context that calls another context signs as its own process, for no person (TPL-0030). Its token names no tenant, so the called API cannot tell for which tenant the process asks: the operation takes the tenant as a parameter, and the called context trusts the process to send the right one. Keep such operations few, and say in the API document that only a process may call them.

## 3. The actor

The actor of each context gets the tenant as a field, and the handler fills it from the caller.
Every use case then takes the tenant from the actor, and from nowhere else: no input has a tenant of its own.
The rules by object compare the tenant first. An object of another tenant does not exist for the actor: the API answers 404, as for an id that no object has, and not 403, which would say that the object exists.
A consumer of events runs as the process of its context. The tenant of what it handles is a fact of the event: the context that publishes puts it into the data of the event, in the JSON Schema of the event (the guide [Change an event](event-changes.md)).

## 4. The tables

Each table of a context gets a column for the tenant, without a default, and every query names it.

- A new table has the column from its first version, `NOT NULL`. A table with rows gets it in steps, as [Change a schema](change-a-schema.md) describes: nullable first, then filled, then required.
- A rule of uniqueness holds inside a tenant: the column is the first part of each unique constraint and of each exclusion constraint, so that two tenants can use the same name.
- The column is the first column of each index that a query of one tenant uses.
- Every query of sqlc takes the tenant as a parameter, also a query by id: `WHERE tenant_id = $1 AND id = $2`. A query that forgets it reads the data of every tenant, and no check of the template sees that.

Row-level security of PostgreSQL can hold the last point a second time: a policy on each table compares the column with a setting of the transaction, which the code sets from the tenant of the actor where it begins the transaction of a use case (TPL-0032). The runtime role of a context must then not own its tables, which TPL-0009 already says, since an owner passes the policies. It is a second line and not the first: the queries still name the tenant, so that their plans use the indexes.

## Test it

- The API tests of each operation call it as a person of another tenant, and expect 404 for one object and an empty page for a list. `platform/apitest` sends a request as a person with roles (`Client.As`); extend it by the tenant.
- An integration test of each context writes rows of two tenants and reads as one.
- A scenario in a browser signs in as people of two tenants, as `frontend/e2e/` does for two people.
