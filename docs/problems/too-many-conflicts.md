# The change met other changes on every try

An API answers with this problem, in the form of RFC 9457, together with the HTTP status code 409.

## What it means

The service tried the change three times, and each time another request changed the same data at the same moment. It stored nothing of the request.

## What to do

Send the same request again a moment later. A request that names a version in `If-Match` and meets a change of the resource itself gets [precondition-failed](precondition-failed.md) instead: read the resource again first.
