import { request } from "../../lib/api";

export type FactKind = "skill" | "experience" | "education" | "project";

export type Fact = {
  kind: FactKind;
  name: string;
  detail: string;
  evidence: string;
};

export const factLabel: Record<FactKind, string> = {
  skill: "Skill",
  experience: "Experience",
  education: "Education",
  project: "Project",
};

export type Draft = {
  id: string;
  reviewed: boolean;
  facts: Fact[];
};

function resumeRoute(resumeId: string, action: string) {
  return `/resumes/${encodeURIComponent(resumeId)}/${action}`;
}

export async function getDraft(resumeId: string, signal: AbortSignal): Promise<Draft | null> {
  const response = await request(resumeRoute(resumeId, "draft"), { signal });
  return response.json();
}

export async function extractDraft(resumeId: string): Promise<Draft> {
  const response = await request(resumeRoute(resumeId, "extract"), { method: "POST" });
  return response.json();
}

export async function confirmDraft(resumeId: string, draftId: string, selected: number[]) {
  await request(resumeRoute(resumeId, "confirm"), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ draftId, selected }),
  });
}

export async function getProfile(signal: AbortSignal): Promise<{ facts: Fact[]; revision: number }> {
  const response = await request("/profile", { signal });
  return response.json();
}
