# The caller may not do this

An API answers with this problem, in the form of RFC 9457, together with the HTTP status code 403.

## What it means

The request has a valid token, so the API knows who calls, and that caller may not do what the request asks.
An operation that needs a role refuses a person without it, and the process of a context, which has no roles: the detail names the role that the operation needs.
An operation that only a person calls, such as booking a room in the name of the person, refuses the process of a context, and a person whose token names an id or an email address that the operation cannot keep: the detail states the rule that the token breaks.
The problem does not repeat the token, the roles, or the email address of the caller.

## What to do

Sending the request again changes nothing.
A person who needs to do this asks for the role at the provider with which they sign in, and signs in again: the roles of a person change only at a new sign-in.
A person whose id or email address the operation cannot keep asks the provider to correct it, and signs in again.
A context whose process gets this problem calls an operation that is not meant for it.
