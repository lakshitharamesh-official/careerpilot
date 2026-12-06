export async function request(path: string, init?: RequestInit) {
  const response = await fetch(`/api/v1${path}`, init);
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    throw new ApiError(
      response.status,
      body?.error?.message ?? "Could not reach CareerPilot. Try again.",
      body?.error?.code,
    );
  }
  return response;
}

export class ApiError extends Error {
  constructor(readonly status: number, message: string, readonly code?: string) {
    super(message);
  }
}

export function apiErrorMessage(error: unknown) {
  return error instanceof ApiError
    ? error.message
    : "Could not reach CareerPilot. Try again.";
}
