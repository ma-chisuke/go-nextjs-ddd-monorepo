# Run the services locally

This guide starts the local system on your machine, shows where to see what it does, runs its parts from their source, and stops it.
You need Docker, and the tools that `make setup` installs.

<!-- init:remove:begin -->
With the samples of the template, it also books a room in the browser and through the APIs with curl, and shows the mail that Notification sends about the booking.

<!-- init:remove:end -->
## Start the system

```sh
make up
```

`make up` starts everything in Docker Compose, in this order:

1. The key pairs of the issuers of tokens of the local system, made once on this machine with the command `apitoken` of `backend/` and kept in `.cache/api-token/` ([Call an API with a token](#call-an-api-with-a-token)).
2. PostgreSQL 18, with `db/bootstrap.sql`, `db/local.sql`, and the `schema.sql` of each context applied (`tools/scripts/db.sh up`).
3. AWS Emulator, built from `infra/local/aws-emulator/Dockerfile` (TPL-0017).
4. The event bus `contexts`, the queue of each context that consumes events, with its dead-letter queue and its rule, and the schedules of the jobs that run through such a queue, which Terraform creates in the emulator from `infra/local/` (`tools/scripts/aws.sh apply`). The first apply after the emulator starts takes about 25 seconds for each queue, because the AWS provider waits that long after it creates one. An apply without changes takes a few seconds.
5. Mailpit, the stand-in for the provider of OpenID Connect (`oidc`), every process of every context, built from `backend/Dockerfile`, and the frontend, built from `frontend/Dockerfile`. `make up` waits until each one is healthy.
6. If step 3 started the emulator anew, a restart of the services that call it, so that they read its new CA ([When AWS Emulator restarts](#when-aws-emulator-restarts)).

<!-- init:remove:begin -->
With the samples, step 4 creates the queues of Notification and of Reservation and their dead-letter queues, and the schedule of the job `remind-organizers` of Reservation, and the first apply takes about a minute. The job `summarize-usage` of Reservation, of the way `task`, gets no schedule ([Run a job](#run-a-job)). The processes of step 5 are the APIs of Facility and Reservation, the relays of Facility (`facility relay`) and of Reservation (`reservation relay`), the consumer of Reservation (`reservation consumer`), and the worker of Notification (`notification`).

<!-- init:remove:end -->
Start the system with `make up`, not with `docker compose up` alone: the schemas and the AWS resources are applied from the host, with the pgschema and the Terraform that mise pins, a relay refuses to start without its bus, and an API refuses to start without the keys of the issuers that it trusts.

Each service listens on the loopback address only:

| Service | Address | Variable for another port |
|---|---|---|
| PostgreSQL | `127.0.0.1:15432` | `POSTGRES_PORT` |
| AWS Emulator | `https://localhost:19297` | `AWS_PORT` |
| Mailpit, its web interface | `http://127.0.0.1:18025` | `MAILPIT_PORT` |
| The stand-in provider of OpenID Connect (`oidc`) | `https://oidc.localhost:18090` | `OIDC_PORT` |
| The frontend (`web`) | `http://127.0.0.1:13000` | `WEB_PORT` |

<!-- init:remove:begin -->
The APIs of the samples listen next to them:

| Service | Address | Variable for another port |
|---|---|---|
| Facility | `http://127.0.0.1:18081` | `FACILITY_PORT` |
| Reservation | `http://127.0.0.1:18082` | `RESERVATION_PORT` |

<!-- init:remove:end -->
The API of a context publishes a port of its own, which its service in `compose.yaml` names. A relay or a worker publishes no port. Mailpit accepts SMTP on port 1025 from the other containers only.

Every published port lies below 32768, and a port that you choose with a variable should too. From 32768 up, Linux and macOS hand out ports by themselves, also to outgoing connections. A test that holds a connection to PostgreSQL can then sit on the port that a service is about to publish, and the service fails to start with "address already in use".

Check: `curl -i http://127.0.0.1:13000/healthz` answers `200 OK`, the `/healthz` of each API answers `204 No Content`, and `docker compose ps` shows every service as healthy.
The service `oidc-certificate` is the exception: it makes the certificate of the stand-in, and exits.

<!-- init:remove:begin -->
With the samples, `curl -i http://127.0.0.1:18081/healthz` and `curl -i http://127.0.0.1:18082/healthz` are the health checks of the two APIs.

<!-- init:remove:end -->
## Sign in

Every page of the frontend asks a person to sign in first (TPL-0030). In the local system, the provider of OpenID Connect is a stand-in: mock-oauth2-server, the service `oidc` of `compose.yaml`, which signs in under any name with no password.

1. Open <http://127.0.0.1:13000>. The frontend sends the browser to the login page of the stand-in, at `https://oidc.localhost:18090`.
2. The first time, the browser warns that the connection is not private: it does not trust the certificate of the stand-in. Go on to the site, in Chrome with "Advanced" and then "Proceed to oidc.localhost (unsafe)".
3. Type an email address, such as `alice@example.com`, and choose "Sign-in". The frontend shows the page that you opened, with the address and "Sign out" in its header.

An address that begins with `staff`, such as `staff-1@example.com`, also has the role `staff`: the stand-in puts it in the claim `groups`, which `OIDC_ROLES_CLAIM` names. A name without `@` has no email address, and the frontend refuses the sign-in. The session ends one hour after the sign-in, or with "Sign out".

The frontend of the local system has a secret at the stand-in, `OIDC_CLIENT_SECRET`, and sends it with the code. In AWS, the frontend is a public client of Amazon Cognito: it has no `OIDC_CLIENT_SECRET`, and PKCE alone proves that a code is its own, as PKCE does here too ([Deploy to AWS](deploy.md)). It signs a person out at `OIDC_SIGN_OUT_URL` where that is set, as in AWS; here it is not, and "Sign out" sends the browser to the `end_session_endpoint` of the discovery document of the stand-in. The frontend refuses either variable when it is empty: leave it unset instead.

Why the browser warns: openid-client, the library with which the frontend signs a person in, reaches a provider over https alone. So the stand-in serves https, with a certificate for `oidc.localhost`, `localhost`, and `127.0.0.1` that the service `oidc-certificate` made on this machine. The frontend trusts it (`NODE_EXTRA_CA_CERTS`); the browser has no reason to. The volume `oidc-tls` keeps the certificate from one start to the next, also after `make down`, so the browser warns again only when it forgets that you went on, or when the volume is removed.

Open the frontend at `127.0.0.1`, not at `localhost`. The stand-in sends the browser back to the origin that `WEB_ORIGIN` names, and the cookie of a sign-in that started at another address does not go there: the frontend shows "Signing in failed".

The stand-in builds the URLs of its endpoints from the address at which it is reached, so the browser and the frontend reach it under one name, `oidc.localhost`: the frontend through a network alias of Compose, and the browser on the loopback address. So the browser must resolve `oidc.localhost` to the loopback address. Chromium, the browser of `make e2e`, does on macOS, whose resolver answers every name under `localhost` with the loopback address; no other browser or system has been checked. Where the name does not resolve, a line `127.0.0.1 oidc.localhost` in `/etc/hosts` makes it.

## Call an API with a token

Every operation of an API needs a token that says who calls, in the header `Authorization: Bearer`, unless its API document marks it as open (`security: []`); the health check `/healthz` needs none (TPL-0030). The frontend signs one for each call, for the person who signed in. For a call with curl, sign one with the key of web, as the frontend does:

```sh
make -s api-token API=<context>
```

It prints a token for the API of the context, of the person `someone` with the email address `someone@example.com`, without roles, that lasts a minute. `PERSON=<id>` names another person, whose address is `<id>@example.com` unless `EMAIL=<address>` names another, `ROLES=staff` gives the roles, separated by commas, and `LIFETIME=10m` makes it last longer. A token of a person always names an address; no answer and no line of the logs repeats it. Make a new token for each request:

```sh
curl -i -H "Authorization: Bearer $(make -s api-token API=<context>)" http://127.0.0.1:<port>/<path>
```

Without a token, or with one for another API, the answer is `401 Unauthorized` with the problem [unauthenticated](../problems/unauthenticated.md). The problem does not say why; the log of the API does: `docker compose logs <context>`, the line "the request has no valid token".

The keys of the local system are in `.cache/api-token/`: `<issuer>.pem`, the private key, and `<issuer>.pub.pem`, the public key, for web and for each context that calls the API of another. No file of the repository holds a key. `tools/scripts/stack.sh` makes them once and gives them to the services through the environment, as an environment in AWS gives its secrets. The checkouts of this machine share the containers, and the services trust the keys of the checkout that started them last: after `make up` in another checkout, run `make up` here again, or the tokens of this checkout get 401.

<!-- init:remove:begin -->
## Book a room in the browser

The frontend is the only service that a browser needs. Its server calls the APIs, and the browser talks to it alone (TPL-0014).

1. Open <http://127.0.0.1:13000>, and [sign in](#sign-in) with an address that begins with `staff`, such as `staff-1@example.com`: only staff registers a room. The first screen lists the rooms of Facility.
2. Choose "Register a room", which the screen offers to staff alone, and register a room with a name, a capacity, its opening hours, and a time zone. The page of the new room follows: the room, its reservations on one day in its time zone, and a form that books it.
3. Choose "Next day", fill in the period and the attendees, and choose "Book the room". You book in your own name: the form says so, with the address with which you signed in, to which the mails about the reservation go. The page of the reservation follows, with forms that reschedule and cancel it.
4. Reschedule the reservation, then cancel it. Each form sends the version of the reservation that the page shows. A change from a page that is out of date, such as a second tab, gets a notice, and the page shows the reservation as it is now. Only the person who booked a reservation reschedules it, and only that person or staff cancels it: signed in as another person without the role `staff`, the page of the reservation offers neither form.
5. Book the room once more, then go back to its page as staff, choose "Retire this room", read what a retirement does, and choose "Retire the room". The room leaves the first screen, and its page says when it was retired and offers no form that books it. Within seconds, the consumer of Reservation cancels the reservation that you booked, and its organizer gets a mail.

The mail of these changes reaches Mailpit, as [See the mail](#see-the-mail) describes for the calls below.

## Book a room through the APIs

Each call carries a new token ([Call an API with a token](#call-an-api-with-a-token)): a person of the staff registers the room, and the person `ann` books it.

1. Register a room in Facility, as a person with the role `staff` (`ROLES=staff`), because only staff registers a room:

   ```sh
   curl -i -X POST http://127.0.0.1:18081/rooms \
     -H "Authorization: Bearer $(make -s api-token API=facility ROLES=staff)" \
     -H 'Content-Type: application/json' \
     -d '{"name":"Aoba","capacity":8,"openFrom":"09:00","openUntil":"18:00","timeZone":"Asia/Tokyo"}'
   ```

   The answer is `201 Created`, with the room in the body and its URL in `Location`. Without `ROLES=staff`, it is `403 Forbidden` with the problem [forbidden](../problems/forbidden.md). Keep the id of the room:

   ```sh
   room=<the id of the room>
   ```

   If a room named Aoba exists already, the answer is `409 Conflict` with the problem room-name-taken: choose another name, or find the room with `curl -H "Authorization: Bearer $(make -s api-token API=facility)" http://127.0.0.1:18081/rooms`.

2. Book the room from 10:00 to 11:00 in Tokyo, two days from now, as the person `ann` with the address `ann@example.com`:

   ```sh
   day=$(date -d '+2 days' +%F 2> /dev/null || date -v+2d +%F)   # GNU date, or the date of macOS
   curl -i -X POST http://127.0.0.1:18082/reservations \
     -H "Authorization: Bearer $(make -s api-token API=reservation PERSON=ann EMAIL=ann@example.com)" \
     -H 'Content-Type: application/json' \
     -H "Idempotency-Key: aoba-$day-10" \
     -d "{\"roomId\":\"$room\",\"startsAt\":\"${day}T10:00:00+09:00\",\"endsAt\":\"${day}T11:00:00+09:00\",\"attendees\":4}"
   ```

   Reservation asks Facility for the room, with a token that it signs itself as `reservation`, applies the rules, and answers `201 Created` with the reservation, its URL in `Location`, and `ETag: "1"`. It writes instants in UTC. The person of the token organizes the reservation: the answer names the organizer by the id, `"organizerId":"ann"`, and the mails about the reservation go to the address of the token, which no answer shows. Keep the id:

   ```sh
   reservation=<the id of the reservation>
   ```

   The same request sent again, with the same `Idempotency-Key`, gets the same reservation and books nothing new.

3. Reschedule it, naming the version that you read:

   ```sh
   curl -i -X PATCH http://127.0.0.1:18082/reservations/$reservation \
     -H "Authorization: Bearer $(make -s api-token API=reservation PERSON=ann)" \
     -H 'Content-Type: application/json' -H 'If-Match: "1"' -d '{"attendees":6}'
   ```

   The answer is `200 OK` with `ETag: "2"`. The same request again gets `412 Precondition Failed`, because the reservation is no longer at version 1. Only the organizer reschedules a reservation: with the token of another person, `PERSON=bob`, the answer is `403 Forbidden` with the problem [not-the-organizer](../problems/not-the-organizer.md), whatever version the request names.

4. Cancel it, as the person `bob`, who did not book it:

   ```sh
   curl -i -X POST http://127.0.0.1:18082/reservations/$reservation/cancellation \
     -H "Authorization: Bearer $(make -s api-token API=reservation PERSON=bob)" -H 'If-Match: "2"'
   ```

   The answer is `403 Forbidden` with the problem not-the-organizer: the organizer cancels a reservation, and so does staff. Send the same request as a person of the staff, `PERSON=sue ROLES=staff`. The answer is `200 OK`, with the status `cancelled` and `ETag: "3"`. The reservation still names `ann` as its organizer.

5. Stop Facility, and repeat the booking of step 2 with a new `Idempotency-Key`. Reservation answers `503 Service Unavailable` with the problem facility-unavailable and `Retry-After: 10`. Then start Facility again.

   ```sh
   docker compose stop facility
   # the booking of step 2, with another Idempotency-Key
   docker compose start facility
   ```

<!-- init:remove:end -->
## See the mail

The mail that the services send in the local system reaches Mailpit, which shows it at <http://127.0.0.1:18025>.

<!-- init:remove:begin -->
The booking, the rescheduling, and the cancellation each wrote an event to the outbox of Reservation. Within a few seconds, the relay publishes each to the bus, the rule of Notification sends it to its queue, and the worker sends a mail to Mailpit.

Open <http://127.0.0.1:18025>. It holds three mails to `ann@example.com`, one for each change, the cancellation by staff included: their subjects start with `Reservation confirmed` for the booking, `Reservation rescheduled` for the rescheduling, and `Reservation cancelled` for the cancellation. The repeated booking of step 2 and the refused requests sent none.

<!-- init:remove:end -->
Each process writes one JSON record per line to its log. To follow an event, read the logs of the relay that published it and of the worker that consumed it; each record names the `event_id`:

```sh
docker compose logs <relay> <worker>
```

<!-- init:remove:begin -->
With the samples, these are the relay of Reservation and the worker of Notification: `docker compose logs reservation-relay notification`. The retirement of a room goes from the relay of Facility to the consumer of Reservation, which cancels the reservations of the room, and their mails go the same way as the others: `docker compose logs facility-relay reservation-consumer`.

<!-- init:remove:end -->
Mailpit keeps the mail on a temporary file system, so the mail is gone when its container stops.

## Look at the queues

`mise.toml` pins the command-line tool of AWS, `aws`, for the deployment. Point it at the emulator with the environment that `tools/scripts/aws.sh` prints, in a shell in which mise is active (or put `mise exec --` before each command):

```sh
eval "$(tools/scripts/aws.sh env)"
aws sqs list-queues
aws sqs get-queue-attributes --attribute-names ApproximateNumberOfMessages \
  --queue-url https://sqs.us-east-1.amazonaws.com/000000000000/<context>-events-dlq
aws events list-rules --event-bus-name contexts
```

The environment sets `AWS_ENDPOINT_URL` to the port of the emulator, `AWS_CA_BUNDLE` to the CA that `make up` copied to `.cache/aws-emulator/ca.pem`, and placeholder credentials: the emulator checks no signature. The emulator names its queues as AWS does, with the account `000000000000`, and answers for those URLs on its own endpoint.

A message that the worker of a context could not handle five times waits in the dead-letter queue of the context, `<context>-events-dlq`, and the log of the worker names the error of each attempt.

<!-- init:remove:begin -->
With the samples, the dead-letter queues are `notification-events-dlq` and `reservation-events-dlq`.

<!-- init:remove:end -->
## Run a job

A job is scheduled work of a context (TPL-0036). In AWS, a schedule of EventBridge Scheduler starts it at its time, in one of two ways ([Add a scheduled job](add-a-job.md#choose-the-way)). For a job of the way `queue`, the schedule puts a message on the queue of the context, and the consumer of the context runs the job. For a job of the way `task`, it starts a task of ECS of the job, which runs the mode `job <job>` of the command of the context once and ends.

`make up` creates the schedules of the jobs of the way `queue` in the emulator, from the module and the file of jobs that the units in AWS use (`infra/live/_units/contexts/<context>.jobs.json`), and the emulator invokes each at its time: while the system runs, each job runs at its time, and the invocations of a time when the consumer does not run wait in the queue for it. To run a job now, without waiting for its time:

```sh
make job CONTEXT=<context> JOB=<job>
```

The target reads the schedule of the job from the emulator, fills in the placeholders of Scheduler in its message, with now as the time for which the invocation was scheduled, and puts the message on the queue of the context, as Scheduler would (`tools/scripts/aws.sh job`). The consumer runs the job at once.
Two runs in the same second are one invocation: the consumer makes the fact of an invocation from the job and that time, and its inbox drops the second.

Follow the run in the log of the consumer, `docker compose logs <consumer>`. The line of the use case names the invocation: `event_type` is `<context>.job.<job>`, and `fact_id` the fact of the invocation. Then the line `the job ran` gives `job`, `scheduled_time`, and the same `fact_id`. A run that found the lock of the job taken writes instead that it did nothing, and the next invocation does the work.

A job of the way `task` has no schedule in the local system, because AWS Emulator runs no task of ECS. For such a job, `make job` runs its mode in a container of the service of compose.yaml that has the name of the context, as `docker compose run --rm --no-deps <context> job <job>`: the container has the image of the context, built again from the code, and the environment of that service. The target reads the way of the job from `<context>.jobs.json`. The lines of the run go to the terminal, and the target prints the status of the run and fails when it is not 0: 0 when the job worked or when another run held its lock, and 1 when it failed. A second run right after the first works again, since the first has let go of the lock. A context without a service of its name in compose.yaml, such as one with jobs alone, needs one to run its jobs this way.

<!-- init:remove:begin -->
With the samples, the job `remind-organizers` of Reservation reminds the organizer of each confirmed reservation that starts within the next 30 minutes. Book a reservation that starts at the next quarter hour but one ([Book a room through the APIs](#book-a-room-through-the-apis)), then run the job, and read the log of the consumer of Reservation:

```sh
make job CONTEXT=reservation JOB=remind-organizers
docker compose logs reservation-consumer
```

Within a few seconds, Mailpit holds a mail to the organizer whose subject starts with `Reservation starts soon`. Another run reminds nobody of that start again; a reservation that is rescheduled is reminded of its new start.

The job `summarize-usage` of Reservation, of the way `task`, writes the usage of each room on each of the seven days of UTC before today into the table `room_usage`. Run it, and read the table in the database of the local system:

```sh
make job CONTEXT=reservation JOB=summarize-usage
docker compose exec postgres psql --username postgres --dbname app \
  --command 'SELECT * FROM reservation.room_usage ORDER BY day, room_id'
```

The lines of the run end with `the job ran`, after the line `the usage of the rooms was summarized`, which gives the first and the last day and the numbers of the rows written and removed. A second run writes and removes nothing while no reservation of those days changes. A reservation counts once its day of UTC is over, and the bookings of this guide start in the future, so the table stays empty until such a day has passed.

<!-- init:remove:end -->
## When AWS Emulator restarts

AWS Emulator keeps its state in memory, and makes a new CA at every start. After its container restarts, the bus and the queues are gone, and the relays and the workers no longer trust its certificate: they log errors about the certificate or a missing queue, and try again.

1. Create the bus, the queues, and the schedules again, and copy the new CA to `.cache/aws-emulator/ca.pem`:

   ```sh
   make aws-apply
   ```

2. Restart the services that call the emulator, those that mount its CA, so that they read the new CA:

   ```sh
   docker compose restart <service>...
   ```

<!-- init:remove:begin -->
With the samples, these services are `facility-relay`, `reservation-relay`, `reservation-consumer`, and `notification`.

<!-- init:remove:end -->
`make up` does both steps when it starts the emulator anew. After the emulator restarts in any other way, such as `docker compose restart aws`, run them by hand.
Events wait in the outbox meanwhile, so none is lost; the relay publishes them once it can.
`make aws-server` starts the emulator alone, without the other services, and copies its CA. The tests use it: `make test-integration`, `make smoke`, and `make e2e` start the emulator before they run.

`make rehearse-infra`, part of `make check-all`, uses the same emulator for another purpose: it applies the units of stg to it and plans those of prd against them ([Deploy to AWS](deploy.md#without-an-aws-account)). It works in the Region `ap-northeast-1`, while the local system lives in `us-east-1`, and the queues and buses of one Region are apart from those of another, so the rehearsal leaves the local system alone. What it creates stays in the emulator until the emulator restarts.

## Run an API from its source

To run an API with your own build, start it with `go run` against the local PostgreSQL. Each command reads its configuration from the environment; the comment at the top of `backend/cmd/<context>/main.go` lists the variables. Every API listens on `:8080` by default, so give each a port of its own.
`mise exec --` puts the Go of `mise.toml` on the `PATH`; a shell in which mise is active does not need it.

`make db-up` starts PostgreSQL alone and applies the schemas, if `make up` has not. In a Git worktree, `make db-server` starts it only if it does not run, and leaves a container that another checkout started alone.

Start the API of a context as the runtime role of the context. In the local database, the password of a role is its name (`db/local.sql`). The API trusts the tokens of the callers that `x-callers` of its API document names, and of no other issuer (TPL-0033), and needs the public key of each in `API_TOKEN_PUBLIC_KEY_1_<CALLER>`, one key in one variable; without it, it does not start. `API_TOKEN_PUBLIC_KEY_2_<CALLER>` holds one more key of a caller while a key is replaced, which the local system never does. The keys of web, and of each context that calls an API, are in `.cache/api-token/`, which `make up` or `make api-token` makes. For an API that web alone calls:

```sh
cd backend
DATABASE_URL='postgres://<context>_runtime:<context>_runtime@127.0.0.1:15432/app?sslmode=disable' \
API_TOKEN_PUBLIC_KEY_1_WEB="$(cat ../.cache/api-token/web.pub.pem)" \
HTTP_ADDR=127.0.0.1:8081 \
mise exec -- go run ./cmd/<context>
```

An API that calls the API of another context also reads the base URL of the other from the environment, and its own private key in `API_TOKEN_SIGNING_KEY`, as the same comment says. The API that it calls names it in `x-callers` of its document, and gets its public key in `API_TOKEN_PUBLIC_KEY_1_<CALLER>`. The tokens of [Call an API with a token](#call-an-api-with-a-token) work against these APIs too.

To run a relay from its source, point it at the emulator with the environment of `tools/scripts/aws.sh`:

```sh
make aws-server aws-apply
eval "$(tools/scripts/aws.sh env)"
cd backend
DATABASE_URL='postgres://<context>_runtime:<context>_runtime@127.0.0.1:15432/app?sslmode=disable' \
EVENT_BUS_NAME=contexts \
HTTP_ADDR=127.0.0.1:8083 \
mise exec -- go run ./cmd/<context> relay
```

Several relays can run on one outbox, so this one and the one of `make up` share the events. A worker that sends mail needs Mailpit over SMTP, which only the containers reach, so run it with `make up`.

Every process of the backend sends its traces and its metrics with OTLP over HTTP to the collector that `OTEL_EXPORTER_OTLP_ENDPOINT` names, such as `OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318` for a collector of your own, and sends nothing without the variable, as in the local system (TPL-0035). The web server reads the same variables ([Observe the backend and the web server](observe.md#the-web-server)).

<!-- init:remove:begin -->
With the samples, start Facility in one terminal. Its document names web and Reservation, so it needs the keys of both:

```sh
cd backend
DATABASE_URL='postgres://facility_runtime:facility_runtime@127.0.0.1:15432/app?sslmode=disable' \
API_TOKEN_PUBLIC_KEY_1_WEB="$(cat ../.cache/api-token/web.pub.pem)" \
API_TOKEN_PUBLIC_KEY_1_RESERVATION="$(cat ../.cache/api-token/reservation.pub.pem)" \
HTTP_ADDR=127.0.0.1:8081 \
mise exec -- go run ./cmd/facility
```

In another terminal, start Reservation, and tell it where Facility is, and with which key it signs its calls:

```sh
cd backend
DATABASE_URL='postgres://reservation_runtime:reservation_runtime@127.0.0.1:15432/app?sslmode=disable' \
FACILITY_API_URL=http://127.0.0.1:8081 \
API_TOKEN_PUBLIC_KEY_1_WEB="$(cat ../.cache/api-token/web.pub.pem)" \
API_TOKEN_SIGNING_KEY="$(cat ../.cache/api-token/reservation.pem)" \
HTTP_ADDR=127.0.0.1:8082 \
mise exec -- go run ./cmd/reservation
```

The calls of [Book a room through the APIs](#book-a-room-through-the-apis) work against these ports, `8081` and `8082`, as well. The events of these bookings reach Mailpit too, if the relay and the worker of `make up` run: the relay reads the same outbox.
The relays of the samples are those of Facility, `go run ./cmd/facility relay` as the role `facility_runtime`, and of Reservation, `go run ./cmd/reservation relay` as the role `reservation_runtime`. The worker of Notification sends mail, and the consumer of Reservation reads its queue in the emulator, so both run with `make up`.

<!-- init:remove:end -->
## Run the frontend from its source

To see a change to the frontend without building its image, run the development server of Next.js against the APIs of the local system:

```sh
make frontend-dev
```

It serves the frontend at <http://127.0.0.1:3000>, and reloads a page when its source changes. It calls each API at the port that `compose.yaml` publishes for it, unless the environment names another base URL, one variable for each API (`make/frontend.mk`).

It signs a person in at the stand-in of the local system, which must run, and signs the tokens for the APIs with the key of web in `.cache/api-token/web.pem`, as the frontend of `make up` does. The server checks these settings when it starts, as the image does: `SESSION_KEY_1`, `WEB_ORIGIN`, `OIDC_ISSUER_URL`, `OIDC_CLIENT_ID`, `OIDC_ROLES_CLAIM`, and `API_TOKEN_SIGNING_KEY`, and `SESSION_KEY_2`, `OIDC_CLIENT_SECRET`, and `OIDC_SIGN_OUT_URL` where they are set. With one missing or wrong, it writes the line `the server cannot start` with the message of the setting and ends; `make frontend-dev` sets them (`make/frontend.mk`). It reaches the stand-in at `https://127.0.0.1:18090`, an address that every machine resolves and that the certificate names, and trusts the certificate, which it copies from the container to `.cache/oidc/ca.pem`. The browser warns once for that address too, as in [Sign in](#sign-in).

<!-- init:remove:begin -->
With the samples, it calls the APIs at the ports of the table in [Start the system](#start-the-system), or at the ports that `FACILITY_PORT` and `RESERVATION_PORT` name. To call the APIs that you run from their source, set the base URLs: `FACILITY_API_URL=http://127.0.0.1:8081 RESERVATION_API_URL=http://127.0.0.1:8082 make frontend-dev`.

<!-- init:remove:end -->
## The test database

`make test-integration` runs the tests behind the build tag `integration` on a database of their own, `app_test`, on the same PostgreSQL. `tools/scripts/db.sh init` creates it with every schema. The local system uses the database `app`, so the relay of the running system never takes an event that a test wrote to an outbox, and a test never meets the rows of the system.

## The smoke test, the end-to-end test, and stopping

`make smoke` starts the services if they are not running, and runs the smoke test of `backend/test/smoke/` against them over HTTP. The test signs its tokens with the key of web, which it gets in `API_TOKEN_SIGNING_KEY`. Without a smoke test, it shows that every service starts and is healthy. `make check-all` runs it.

`make e2e` starts the services in the same way, and runs the scenarios of `frontend/e2e/` in a browser with Playwright. `make check-all` runs it too. The browser is Chromium, in the build that the version of Playwright names. The first run with a scenario downloads it into `.cache/ms-playwright/`; `make setup` does not.
Each scenario signs in at the stand-in as a person of its own, and Playwright accepts the certificate of the stand-in (`ignoreHTTPSErrors` in `frontend/playwright.config.ts`). The scenarios of `frontend/e2e/sign-in.spec.ts` sign in and out, and open the answer of a provider to a sign-in that nobody started.

```sh
make smoke
make e2e
```

Each of the two tests stops the services that it started, and leaves those that ran before, such as the services of `make up`. When both run at once, as in `make check-all`, the second waits for the first.

<!-- init:remove:begin -->
With the samples, the smoke test runs one booking across Facility and Reservation over HTTP, checks every response against the two API documents, and waits for the three mails of the booking in Mailpit. It then books a reservation that starts soon, runs the job `remind-organizers` with `make job`, and waits for the reminder. It runs the job `summarize-usage` twice with `make job`, and expects the status 0 and a second run that writes nothing. In the main scenario of `make e2e`, a person registers a room, books it, reschedules, and cancels, gets the three mails, and retires the room. Three more scenarios send what a form refuses: a period that is booked already, a change from a page that is out of date, and a form that is not filled in. One sends a form after the session ended, and registers nothing. Two retire a room. In the first, staff retire a room that another person booked: the room leaves the first screen and takes no booking, its reservation is cancelled with a mail, and forms loaded before the retirement get the words of the screen. In the second, a retirement sent by a person who is no longer of the staff, or after the session ended, retires nothing.

<!-- init:remove:end -->
`make down` stops every container, and keeps the data of PostgreSQL and the certificate of the stand-in. The state of AWS Emulator and the mail in Mailpit are gone. `make db-down` deletes the data of PostgreSQL.

## Update AWS Emulator

No Renovate rule updates the version of AWS Emulator yet (TPL-0017), so the update is a change by hand to `infra/local/aws-emulator/Dockerfile`:

1. Find the new version in the list that the comment at the top of the Dockerfile names.
2. Change `EMULATOR_VERSION`, and the two checksums `EMULATOR_SHA256_ARM64` and `EMULATOR_SHA256_AMD64`. `curl --location <URL of the package> | shasum -a 256` gives the checksum of each package, the one for `aarch64` and the one for `x86_64`. The URL of a package is in the `RUN` instruction of the Dockerfile.
3. Run `make up`, which builds the image and recreates the container of the emulator, and `make test-integration smoke rehearse-infra`. The integration tests that call the emulator, such as those of `platform/awsevents` and of an adapter to Amazon SES, the smoke test, and the rehearsal show whether the new version still does what the template relies on. The build fails when the package does not match its checksum or the signature of AWS.
