import { useEffect, useState, type FormEvent } from "react";
import { ExperienceComparison } from "./ExperienceComparison";
import { ApiError, apiErrorMessage, request } from "../../lib/api";

type Job = {
  id: string;
  title: string;
  description: string;
  source?: JobSource;
};

type JobSource = {
  url: string;
  provider?: string;
  company?: string;
  location?: string;
  departments?: string[];
  observedAt: string;
  updatedAt?: string;
  salary?: { minCents: number; maxCents: number; currency: string; title?: string }[];
};

type ImportPreview = {
  importId: string;
  title: string;
  description: string;
  source: JobSource;
};

function JobSourceDetails({ source }: { source: JobSource }) {
  const details = [source.company, source.location, ...(source.departments ?? [])].filter(Boolean).join(" · ");
  return (
    <div className="space-y-1 text-sm text-muted">
      {details && <p>{details}</p>}
      {source.salary?.map((range, index) => {
        const amount = new Intl.NumberFormat(undefined, { style: "currency", currency: range.currency });
        return (
          <p key={index}>
            {range.title ? `${range.title} · ` : ""}
            {amount.format(range.minCents / 100)} – {amount.format(range.maxCents / 100)}
          </p>
        );
      })}
      <p>
        <a className="text-action" href={source.url} target="_blank" rel="noreferrer">{source.provider || "Greenhouse"} posting</a>
        {" · Source checked "}{new Date(source.observedAt).toLocaleString()}
      </p>
      {source.updatedAt && <p>Posting updated {new Date(source.updatedAt).toLocaleDateString()}</p>}
    </div>
  );
}

type Requirement = {
  name: string;
  priority: "required" | "preferred";
  evidence: string;
};

type Match = {
  score: number | null;
  matched: Requirement[];
  missing: Requirement[];
  matchedWeight: number;
  totalWeight: number;
  model?: string;
};

function RequirementList({ title, items }: { title: string; items: Requirement[] }) {
  if (items.length === 0) return null;
  return (
    <section className="mt-5">
      <h3 className="text-sm font-semibold">{title}</h3>
      <ul className="mt-1 divide-y divide-line">
        {items.map((item) => (
          <li key={item.name} className="wrap-anywhere py-3 text-sm">
            <span className="font-medium">{item.name}</span>{" "}
            <span className="text-muted">· {item.priority}</span>
            <q className="mt-1 block text-muted">{item.evidence}</q>
          </li>
        ))}
      </ul>
    </section>
  );
}

type Props = {
  profileRefresh: number;
  onMatchSaved: () => void;
  selectedPosting: string | null;
  onPostingLoaded: () => void;
  onTailorResume: (jobId: string) => void;
  onOpenProfile: (jobId: string) => void;
  selectedSavedJobId: string | null;
  onSavedJobOpened: () => void;
  experienceRefresh: number;
  manualLinkedIn: boolean;
};

export function JobMatcher({
  profileRefresh, onMatchSaved, selectedPosting, onPostingLoaded, onTailorResume,
  onOpenProfile, selectedSavedJobId, onSavedJobOpened, experienceRefresh, manualLinkedIn,
}: Props) {
  const [jobs, setJobs] = useState<Job[]>([]);
  const [active, setActive] = useState<Job | null>(null);
  const [result, setResult] = useState<{ match: Match; profileRefresh: number } | null>(null);
  const [error, setError] = useState("");
  const [needsSkills, setNeedsSkills] = useState(false);
  const [listError, setListError] = useState("");
  const [busy, setBusy] = useState(false);
  const [importing, setImporting] = useState(false);
  const [importError, setImportError] = useState("");
  const [preview, setPreview] = useState<ImportPreview | null>(null);
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [linkedinURL, setLinkedinURL] = useState("");
  const [company, setCompany] = useState("");
  const [location, setLocation] = useState("");
  const [manualOpen, setManualOpen] = useState(false);
  const [manualError, setManualError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    request("/jobs", { signal: controller.signal })
      .then((response) => response.json() as Promise<{ items: Job[] }>)
      .then(({ items }) => {
        if (!controller.signal.aborted) {
          setJobs((current) => [...current, ...items.filter((item) => !current.some(({ id }) => id === item.id))].slice(0, 20));
        }
      })
      .catch((error: unknown) => {
        if (!controller.signal.aborted) setListError(apiErrorMessage(error));
      });
    return () => controller.abort();
  }, []);

  useEffect(() => {
    if (!selectedSavedJobId || busy || importing || selectedPosting) return;
    const controller = new AbortController();
    const select = (saved: Job) => {
      if (active?.id !== saved.id) {
        setActive(saved);
        setResult(null);
        setError("");
        setNeedsSkills(false);
        setManualOpen(false);
        setManualError("");
      }
      onSavedJobOpened();
    };
    const saved = jobs.find(({ id }) => id === selectedSavedJobId);
    if (saved) {
      select(saved);
      return;
    }
    request(`/jobs/${encodeURIComponent(selectedSavedJobId)}`, { signal: controller.signal })
      .then((response) => response.json() as Promise<Job>)
      .then((job) => {
        if (controller.signal.aborted) return;
        setJobs((current) => [job, ...current.filter(({ id }) => id !== job.id)].slice(0, 20));
        select(job);
      })
      .catch((error: unknown) => {
        if (!controller.signal.aborted) {
          setError(apiErrorMessage(error));
          onSavedJobOpened();
        }
      });
    return () => controller.abort();
  }, [active?.id, busy, importing, jobs, onSavedJobOpened, selectedPosting, selectedSavedJobId]);

  useEffect(() => {
    if (!selectedPosting || busy || importing) return;
    const controller = new AbortController();
    setImportError("");
    setError("");
    setNeedsSkills(false);
    setResult(null);
    setManualOpen(false);
    setManualError("");
    request("/jobs/discover/import", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ url: selectedPosting }),
      signal: controller.signal,
    })
      .then((response) => response.json() as Promise<ImportPreview>)
      .then((imported) => {
        if (controller.signal.aborted) return;
        setPreview(imported);
        setTitle(imported.title);
        setDescription(imported.description);
        setActive(null);
      })
      .catch((error: unknown) => {
        if (!controller.signal.aborted) setImportError(apiErrorMessage(error));
      })
      .finally(() => {
        if (!controller.signal.aborted) onPostingLoaded();
      });
    return () => controller.abort();
  }, [selectedPosting, busy, importing, onPostingLoaded]);

  async function matchJob(job: Job) {
    try {
      const response = await request(`/jobs/${encodeURIComponent(job.id)}/matches`, { method: "POST" });
      setResult({ match: await response.json(), profileRefresh });
      setManualOpen(false);
      onMatchSaved();
    } catch (error) {
      if (error instanceof ApiError) {
        if ([429, 502, 503, 504].includes(error.status)) setManualOpen(true);
        if (error.code === "no_confirmed_skills") setNeedsSkills(true);
      }
      throw error;
    }
  }

  async function matchManually(event: FormEvent<HTMLFormElement>, job: Job) {
    event.preventDefault();
    const data = new FormData(event.currentTarget);
    const skills = (name: string) => String(data.get(name)).split(/[,\r\n]+/).map((value) => value.trim()).filter(Boolean);
    setBusy(true);
    setManualError("");
    try {
      const response = await request(`/jobs/${encodeURIComponent(job.id)}/matches/manual`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ required: skills("required"), preferred: skills("preferred") }),
      });
      setResult({ match: await response.json(), profileRefresh });
      setManualOpen(false);
      setError("");
      onMatchSaved();
    } catch (error) {
      if (error instanceof ApiError && error.code === "no_confirmed_skills") setNeedsSkills(true);
      setManualError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  async function importJob(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const url = new FormData(event.currentTarget).get("url");
    setImportError("");
    setImporting(true);
    try {
      const response = await request("/jobs/import", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ url }),
      });
      const imported: ImportPreview = await response.json();
      setPreview(imported);
      setTitle(imported.title);
      setDescription(imported.description);
      setError("");
    } catch (error) {
      setImportError(apiErrorMessage(error));
    } finally {
      setImporting(false);
    }
  }

  async function saveAndMatch(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const manual = (event.nativeEvent as SubmitEvent).submitter?.getAttribute("value") === "manual";
    setError("");
    setNeedsSkills(false);
    setResult(null);
    setManualOpen(false);
    setManualError("");
    setActive(null);
    setBusy(true);
    try {
      const response = await request("/jobs", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          title, description, importId: preview?.importId,
          linkedinUrl: preview ? undefined : linkedinURL.trim(),
          company: preview ? undefined : company,
          location: preview ? undefined : location,
        }),
      });
      const job: Job = await response.json();
      setJobs((items) => [job, ...items.filter(({ id }) => id !== job.id)].slice(0, 20));
      setActive(job);
      setTitle("");
      setDescription("");
      setLinkedinURL("");
      setCompany("");
      setLocation("");
      setPreview(null);
      if (manual) {
        setManualOpen(true);
      } else {
        await matchJob(job);
      }
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  async function runMatch(job: Job) {
    setError("");
    setNeedsSkills(false);
    setResult(null);
    setBusy(true);
    try {
      await matchJob(job);
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section aria-labelledby="jobs-heading">
      <h2 id="jobs-heading" className="text-lg font-semibold tracking-tight">Analyze a posting</h2>
      <p className="mt-2 text-sm text-muted">Save a job to identify its requirements, compare them with your profile, and tailor a resume for it.</p>
      <form onSubmit={importJob} className="mt-4">
        <fieldset disabled={busy || importing || selectedPosting !== null}>
          <label className="block text-sm font-medium">
            Greenhouse job link
            <input className="field" name="url" type="url" placeholder="https://job-boards.greenhouse.io/…" required />
          </label>
          <button className="text-action mt-3 text-sm" type="submit">
            {importing ? "Importing…" : "Import from link"}
          </button>
        </fieldset>
        {importError && <p role="alert" className="mt-3 text-sm text-error">{importError}</p>}
      </form>
      {selectedPosting && <p role="status" className="mt-3 text-sm text-muted">Loading the selected posting…</p>}
      {preview && (
        <div className="mt-4 rounded-md border border-line p-3">
          <JobSourceDetails source={preview.source} />
          <button className="text-action mt-2 text-sm" type="button" disabled={busy || importing || selectedPosting !== null} onClick={() => setPreview(null)}>
            Remove source link
          </button>
        </div>
      )}
      <form onSubmit={saveAndMatch} className="mt-5">
        <fieldset disabled={busy || importing || selectedPosting !== null} className="space-y-3">
          <label className="block text-sm font-medium">
            Job title (optional)
            <input className="field" name="title" maxLength={160} value={title} onChange={(event) => setTitle(event.target.value)} />
          </label>
          {!preview && (
            <details open={manualLinkedIn || undefined} className="rounded-xl border border-line p-3 text-sm">
              <summary className="cursor-pointer font-medium">LinkedIn job details</summary>
              <p className="mt-2 text-muted">Paste the public job link and copy the description yourself.</p>
              <label className="mt-3 block">LinkedIn posting URL
                <input type="url" className="field" placeholder="https://www.linkedin.com/jobs/view/…" value={linkedinURL} onChange={(event) => setLinkedinURL(event.target.value)} />
              </label>
              <div className="mt-3 grid gap-3 sm:grid-cols-2">
                <label>Company<input className="field" maxLength={100} value={company} onChange={(event) => setCompany(event.target.value)} /></label>
                <label>Location<input className="field" maxLength={100} value={location} onChange={(event) => setLocation(event.target.value)} /></label>
              </div>
            </details>
          )}
          <label className="block text-sm font-medium">
            Job description
            <textarea className="field min-h-32 resize-y" name="description" maxLength={16000} required value={description} onChange={(event) => setDescription(event.target.value)} />
          </label>
          <p id="job-analysis-note" className="text-sm text-muted">
            Matching sends the job description to Gemini. Your profile skills are compared locally by the CareerPilot server.
          </p>
          {(description.length > 16000 || title.length > 160) && (
            <p className="text-sm text-muted">Shorten the title to 160 characters and the description to 16,000 characters before saving.</p>
          )}
          <div className="flex flex-wrap items-center gap-3">
            <button type="submit" className="primary" aria-describedby="job-analysis-note" disabled={description.length > 16000 || title.length > 160}>Save and match</button>
            <button type="submit" value="manual" className="secondary" disabled={description.length > 16000 || title.length > 160}>Save and enter skills myself</button>
          </div>
        </fieldset>
      </form>
      {jobs.length > 0 && (
        <label className="mt-6 block text-sm font-medium">
          Recent jobs
          <select
            className="field"
            disabled={busy || importing || selectedPosting !== null}
            value={active?.id ?? ""}
            onChange={(event) => {
              setActive(jobs.find(({ id }) => id === event.target.value) ?? null);
              setResult(null);
              setError("");
              setNeedsSkills(false);
              setManualOpen(false);
              setManualError("");
            }}
          >
            <option value="">Choose a saved job</option>
            {jobs.map((job) => (
              <option key={job.id} value={job.id}>{job.title || job.description.slice(0, 65)}</option>
            ))}
          </select>
        </label>
      )}
      {listError && <p role="alert" className="mt-3 text-sm text-error">{listError}</p>}
      {active && (
        <section className="mt-5 rounded-xl border border-line bg-panel p-4" aria-labelledby="saved-job-heading">
          <p className="text-xs font-medium text-muted">Selected saved job</p>
          <h3 id="saved-job-heading" className="mt-1 wrap-anywhere font-semibold">{active.title || active.description.slice(0, 65)}</h3>
          {active.source && <div className="mt-2"><JobSourceDetails source={active.source} /></div>}
          <details className="mt-3 text-sm" open={manualOpen || undefined}>
            <summary className="cursor-pointer font-medium">View saved description</summary>
            <p className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap wrap-anywhere text-muted">{active.description}</p>
          </details>
          <ExperienceComparison key={`experience-${active.id}`} jobId={active.id} refresh={experienceRefresh} onEdit={() => onOpenProfile(active.id)} />
          {error && <p role="alert" className="mt-3 text-sm text-error">{error}</p>}
          {needsSkills && (
            <button className="text-action mt-2 text-sm" type="button" onClick={() => onTailorResume(active.id)}>
              Add skills from a resume
            </button>
          )}
          <div className="mt-3 flex flex-wrap items-center gap-4">
            <button className="text-action text-sm" type="button" disabled={busy || importing || selectedPosting !== null} onClick={() => void runMatch(active)}>
              {error ? "Retry Gemini" : "Match saved job"}
            </button>
            {!result && (
              <button className="text-action text-sm" type="button" disabled={busy || importing || selectedPosting !== null}
                onClick={() => { setManualOpen((open) => !open); setManualError(""); }}>
                {manualOpen ? "Hide manual entry" : "Enter skills myself"}
              </button>
            )}
          </div>
          {manualOpen && (
            <form key={`manual-${active.id}`} className="mt-4 space-y-3 rounded-xl border border-line bg-surface p-4" onSubmit={(event) => void matchManually(event, active)}>
              <h4 className="text-sm font-semibold">Match without Gemini</h4>
              <p className="text-sm text-muted">Copy the skill names from the posting, separated by commas or new lines. CareerPilot checks each name against the saved text.</p>
              <fieldset className="space-y-3" disabled={busy || importing || selectedPosting !== null}>
                <label className="block text-sm">
                  Required skills
                  <textarea name="required" className="field resize-y" rows={2} placeholder="e.g. Java, SQL" maxLength={10000} />
                </label>
                <label className="block text-sm">
                  Preferred skills
                  <textarea name="preferred" className="field resize-y" rows={2} placeholder="e.g. Docker" maxLength={10000} />
                </label>
                <button className="primary" type="submit">Match these skills</button>
              </fieldset>
              {manualError && <p className="text-sm text-error" role="alert">{manualError}</p>}
            </form>
          )}
        </section>
      )}
      {busy && <p role="status" className="mt-3 text-sm text-muted">Matching job skills…</p>}
      {error && !active && <p role="alert" className="mt-3 text-sm text-error">{error}</p>}
      {result && (
        <section className="mt-6 border-t border-line pt-5" aria-labelledby="match-result">
          <h2 id="match-result" className="text-lg font-semibold">
            {result.match.score === null ? "No skill score available" : `${result.match.score}% skill match`}
          </h2>
          {result.profileRefresh !== profileRefresh && (
            <p role="status" className="mt-2 text-sm text-muted">Your profile changed. Match the saved job again to update this result.</p>
          )}
          {result.match.score === null ? (
            <p className="mt-2 text-sm text-muted">No explicit required or preferred skills were identified.</p>
          ) : (
            <p className="mt-2 text-sm text-muted">
              {result.match.matchedWeight} of {result.match.totalWeight} weighted points matched.
              Required skills count for 2 points and preferred skills for 1. The score uses confirmed skills with the same name.
            </p>
          )}
          {result.match.model === "manual" && <p className="mt-2 text-sm text-muted">Based on the skills you entered from the posting.</p>}
          <RequirementList title="Matched skills" items={result.match.matched} />
          <RequirementList title="Skills missing from your profile" items={result.match.missing} />
          {active && result.match.totalWeight > 0 && (
            <div className="mt-5 border-t border-line pt-4">
              <p className="mb-2 text-sm text-muted">Next, check which requirements are visible in the resume you plan to send.</p>
              <button type="button" className="primary" onClick={() => onTailorResume(active.id)}>Continue to Resume Studio</button>
            </div>
          )}
        </section>
      )}
    </section>
  );
}
