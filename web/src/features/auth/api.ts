import { ApiError, request } from "../../lib/api";
export { apiErrorMessage as authErrorMessage } from "../../lib/api";

export type User = {
  id: string;
  email: string;
};

export type AuthMode = "login" | "register";

type Credentials = {
  email: string;
  password: string;
};

export async function currentUser(): Promise<User | null> {
  try {
    const response = await request("/me");
    const body: { user: User } = await response.json();
    return body.user;
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) return null;
    throw error;
  }
}

export async function authenticate(mode: AuthMode, credentials: Credentials): Promise<User> {
  const response = await request(`/auth/${mode}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(credentials),
  });
  const body: { user: User } = await response.json();
  return body.user;
}

export async function signOut() {
  await request("/auth/logout", { method: "POST" });
}
