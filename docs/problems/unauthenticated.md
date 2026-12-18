# The request has no valid token

An API answers with this problem, in the form of RFC 9457, together with the HTTP status code 401 and the header `WWW-Authenticate: Bearer`.

## What it means

Every operation of an API needs a token that says who calls: a JWT signed with ES256 by an issuer that the API trusts, for this API, and not yet ended.
The request has no such token: none at all, or one that the API does not accept.
The problem does not say what is wrong with the token; the log of the API does.

## What to do

Send the request again with a new token in the header `Authorization: Bearer <token>`.
The server of Next.js signs one for each call; a context that calls the API signs one with its own key, for this API.
If the request carries such a token, the configuration of the API or of the caller is wrong: the document of the API does not name the caller (`x-callers`, TPL-0033), the API does not hold the key of the issuer, or the clocks of the two differ by more than half a minute.
