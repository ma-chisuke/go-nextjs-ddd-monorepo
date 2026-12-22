"use server";

// The Server Functions of Facility. Each one is a public entry point that
// anyone can post to: it reads the session before anything else, narrows
// every value of the form before it calls the API, and returns what the form
// shows for an expected failure instead of throwing. A form imports them, so
// they live outside server/.

import { refresh } from "next/cache";
import { redirect } from "next/navigation";

import { currentPerson } from "@/lib/session/server/session";

import { readRegistration, registrationProblem, type RegistrationState } from "./registration";
import { readRetirement, retirementFailed, type RetirementState } from "./retirement";
import { registerRoom as register, retireRoom as retire } from "./server/rooms";

/** Registers the room that the form asks for, and goes to the page of the new room. */
export async function registerRoom(
  _previous: RegistrationState,
  form: FormData,
): Promise<RegistrationState> {
  await currentPerson();
  const read = readRegistration(form);
  if (!read.ok) {
    return read.state;
  }
  const registered = await register(read.room);
  if (!registered.ok) {
    return registrationProblem(registered.problem, read.values);
  }
  redirect(`/rooms/${registered.value.id}`);
}

/**
 * Retires the room that the form names, and goes back to the page of the
 * room, which then shows it as retired. When the room was retired already,
 * the page reads it again and shows since when.
 */
export async function retireRoom(
  _previous: RetirementState,
  form: FormData,
): Promise<RetirementState> {
  await currentPerson();
  const read = readRetirement(form);
  if (!read.ok) {
    return read.state;
  }
  const retired = await retire(read.roomId);
  if (retired.ok) {
    redirect(`/rooms/${retired.value.id}`);
  }
  const failed = retirementFailed(retired.problem);
  if (failed.stale) {
    refresh();
  }
  return failed.state;
}
