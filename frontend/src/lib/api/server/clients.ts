// The clients of the APIs of the bounded contexts, typed by the API documents
// (TPL-0006). Only the server of Next.js calls the APIs: they live on the
// private network, and the browser talks to Next.js alone (TPL-0014). So this
// module is server-only, and a client component that imports it fails the
// build.
//
// Each request carries a new token of the person who signed in, for the API
// that it goes to (TPL-0030, ../token.ts). The client reads the person
// through currentPerson, so a call without a session sends the person to
// sign in, as a page would. Each request also carries traceparent, so that
// the API continues the trace of the request of the page (TPL-0035,
// lib/telemetry/client.ts).
import "server-only";

import createClient, { type Client, type Middleware } from "openapi-fetch";

import { currentPerson } from "@/lib/session/server/session";
import { tracedFetch } from "@/lib/telemetry/client";

import type { paths as FacilityPaths } from "../facility.gen";
import type { paths as ReservationPaths } from "../reservation.gen";
import { signingKey, signToken } from "../token";

// How long one call to an API may take. A page waits for its data, so an API
// that hangs must not hang the page with it.
const timeoutMs = 5000;

// The base URL of an API comes from the environment at run time, so that one
// image runs in every environment.
function baseUrl(variable: string): string {
  const value = process.env[variable];
  if (!value) {
    throw new Error(
      `${variable} is not set: it holds the base URL of an API, such as http://facility:8080`,
    );
  }
  return value;
}

// The key with which this server signs the tokens, read once for the process
// when the first call needs it. A key that cannot be read is forgotten, so
// that each call says why it fails.
let key: Promise<CryptoKey> | undefined;

function webKey(): Promise<CryptoKey> {
  if (key === undefined) {
    const read = signingKey(process.env);
    key = read;
    read.catch(() => {
      if (key === read) {
        key = undefined;
      }
    });
  }
  return key;
}

// Gives each request a token of the person who signed in, for the API of the
// context `audience`, in the header Authorization.
function authorize(audience: string): Middleware {
  return {
    async onRequest({ request }) {
      const person = await currentPerson();
      const token = await signToken(person, audience, await webKey(), new Date());
      request.headers.set("Authorization", `Bearer ${token}`);
      return request;
    },
  };
}

// The client of the API of the context `audience`, whose base URL the
// environment variable holds.
function client<Paths extends object>(variable: string, audience: string): Client<Paths> {
  const api = createClient<Paths>({
    baseUrl: baseUrl(variable),
    fetch: (request) => tracedFetch(request, { signal: AbortSignal.timeout(timeoutMs) }),
  });
  api.use(authorize(audience));
  return api;
}

/** The client of the Facility API. */
export function facilityApi(): Client<FacilityPaths> {
  return client<FacilityPaths>("FACILITY_API_URL", "facility");
}

/** The client of the Reservation API. */
export function reservationApi(): Client<ReservationPaths> {
  return client<ReservationPaths>("RESERVATION_API_URL", "reservation");
}
