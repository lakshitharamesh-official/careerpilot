import { useEffect, useState, type FormEvent } from "react";
import { apiErrorMessage, request } from "../../lib/api";

const stages = {
  saved: "Saved",
  applied: "Applied",
  interviewing: "Interviewing",
  offer: "Offer",
  rejected: "Rejected",
} as const;

type Stage = keyof typeof stages;
const stageNames = Object.keys(stages) as Stage[];

type SavedJob = { jobId: string; title: string; company: string; sourceUrl?: string | null };
type ApplicationDetails = { notes: string; nextActionOn: string; updatedAt: string };
type Application = SavedJob & ApplicationDetails & {
  status: Stage;
  resumeVersion?: { id: string; resumeId: string; createdAt: string } | null;
};
type TrackerData = { items: Application[]; availableJobs: SavedJob[] };

function Details({ item, onSave }: { item: Application; onSave: (details: ApplicationDetails) => void }) {
  const [notes, setNotes] = useState(item.notes);
  const [date, setDate] = useState(item.nextActionOn);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setPending(true);
    setError("");
    setSaved(false);
    try {
      const response = await request(`/applications/${encodeURIComponent(item.jobId)}/details`, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ notes, nextActionOn: date }),
      });
      onSave(await response.json() as ApplicationDetails);
      setSaved(true);
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setPending(false);
    }
  }

  return (
    <details className="mt-4 border-t border-line pt-3 text-sm">
      <summary className="cursor-pointer font-medium">Notes and follow-up</summary>
      <form className="mt-3 space-y-3" onSubmit={submit}>
        <div>
          <label htmlFor={`notes-${item.jobId}`}>Notes</label>
          <textarea id={`notes-${item.jobId}`} className="field resize-y" rows={3} maxLength={4000} disabled={pending} value={notes} onChange={(event) => { setNotes(event.target.value); setSaved(false); }} />
        </div>
        <div>
          <label htmlFor={`follow-up-${item.jobId}`}>Follow-up date</label>
          <input id={`follow-up-${item.jobId}`} className="field" type="date" disabled={pending} value={date} onChange={(event) => { setDate(event.target.value); setSaved(false); }} />
        </div>
        <button type="submit" className="secondary" disabled={pending}>Save details</button>
        {error && <p className="text-error" role="alert">{error}</p>}
        {saved && <p role="status" className="text-accent">Details saved.</p>}
      </form>
    </details>
  );
}

export function Tracker({ onOpenJobs, onOpenVersion, focusedJobId }: {
  onOpenJobs: () => void;
  onOpenVersion: (resumeId: string, versionId: string) => void;
  focusedJobId: string | null;
}) {
  const [data, setData] = useState<TrackerData | null>(null);
  const [stage, setStage] = useState<Stage | "all">("all");
  const [selectedJob, setSelectedJob] = useState("");
  const [error, setError] = useState("");
  const [announcement, setAnnouncement] = useState("");
  const [busy, setBusy] = useState(false);
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    setError("");
    request("/applications", { signal: controller.signal })
      .then((response) => response.json() as Promise<TrackerData>)
      .then((result) => { if (!controller.signal.aborted) setData(result); })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); });
    return () => controller.abort();
  }, [attempt]);

  async function add(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const job = data?.availableJobs.find(({ jobId }) => jobId === selectedJob);
    if (!job) return;
    setError("");
    setAnnouncement("");
    setBusy(true);
    try {
      const response = await request(`/applications/${encodeURIComponent(job.jobId)}`, { method: "PUT" });
      const saved: Pick<Application, "status" | "updatedAt"> = await response.json();
      setData((previous) => previous && ({
        items: [{ ...job, ...saved, notes: "", nextActionOn: "" }, ...previous.items.filter(({ jobId }) => jobId !== job.jobId)],
        availableJobs: previous.availableJobs.filter(({ jobId }) => jobId !== job.jobId),
      }));
      setSelectedJob("");
      setStage(saved.status);
      setAnnouncement(`${job.title} added to ${stages[saved.status]}.`);
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  async function move(item: Application, status: Stage) {
    setError("");
    setAnnouncement("");
    setBusy(true);
    try {
      const response = await request(`/applications/${encodeURIComponent(item.jobId)}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ status }),
      });
      const updated: Pick<Application, "status" | "updatedAt"> = await response.json();
      setData((previous) => previous && ({
        ...previous,
        items: [{ ...item, ...updated }, ...previous.items.filter(({ jobId }) => jobId !== item.jobId)],
      }));
      setAnnouncement(`${item.title} moved to ${stages[updated.status]}.`);
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  const items = data?.items ?? [];
  const visible = (stage === "all" ? items : items.filter((item) => item.status === stage)).slice();
  if (focusedJobId) visible.sort((a, b) => Number(b.jobId === focusedJobId) - Number(a.jobId === focusedJobId));

  return (
    <>
      {error && (
        <p role="alert" className="mb-4 text-sm text-error">
          {error} {!data && <button className="text-action ml-2" type="button" onClick={() => setAttempt((n) => n + 1)}>Retry</button>}
        </p>
      )}
      {!data && !error && <p role="status" className="text-sm text-muted">Loading applications…</p>}
      <p role="status" className="sr-only">{announcement}</p>
      {data && (
        <>
          <section className="card" aria-labelledby="add-application">
            <h2 id="add-application" className="font-semibold">Track a saved job</h2>
            {data.availableJobs.length ? (
              <form onSubmit={add} className="mt-3 flex flex-wrap items-end gap-3">
                <label className="min-w-0 flex-1 text-sm">
                  Saved job
                  <select className="field" value={selectedJob} disabled={busy} onChange={(event) => setSelectedJob(event.target.value)} required>
                    <option value="">Choose a job</option>
                    {data.availableJobs.map(({ jobId, company, title }) => (
                      <option key={jobId} value={jobId}>{[title, company].filter(Boolean).join(" · ")}</option>
                    ))}
                  </select>
                </label>
                <button className="primary min-h-11" type="submit" disabled={busy || !selectedJob}>Add to tracker</button>
              </form>
            ) : (
              <>
                <p className="mt-2 text-sm text-muted">Save a job from the Jobs page to add it here.</p>
                <button className="text-action mt-3 text-sm" type="button" onClick={onOpenJobs}>Open Jobs</button>
              </>
            )}
          </section>
          {items.length > 0 && (
            <section className="mt-6" aria-labelledby="tracked-heading">
              <h2 id="tracked-heading" className="mb-3 font-semibold">Applications</h2>
              <div className="mb-4 flex flex-wrap gap-2" aria-label="Filter by stage" role="group">
                <button className="filter-button" type="button" aria-pressed={stage === "all"} onClick={() => setStage("all")}>All {items.length}</button>
                {stageNames.map((name) => (
                  <button className="filter-button" type="button" key={name} aria-pressed={stage === name} onClick={() => setStage(name)}>
                    {stages[name]} {items.filter(({ status }) => status === name).length}
                  </button>
                ))}
              </div>
              {visible.length === 0 ? <p className="card text-sm text-muted">No applications at this stage yet.</p> : (
                <ul className="grid gap-3 sm:grid-cols-2">
                  {visible.map((item) => (
                    <li className="card min-w-0" key={item.jobId}>
                      <h3 className="wrap-anywhere font-semibold">{item.title}</h3>
                      {item.company && <p className="mt-1 text-sm text-muted">{item.company}</p>}
                      <label className="mt-4 block text-sm text-muted">
                        Stage
                        <select className="field" aria-label={`Stage for ${item.title}`} value={item.status} disabled={busy}
                          onChange={(event) => void move(item, event.target.value as Stage)}>
                          {stageNames.map((name) => <option value={name} key={name}>{stages[name]}</option>)}
                        </select>
                      </label>
                      {item.nextActionOn && <p className="mt-3 text-sm font-medium text-accent">Follow up {new Date(item.nextActionOn + "T00:00:00").toLocaleDateString()}</p>}
                      <div className="mt-3 flex flex-wrap gap-x-3 gap-y-2 text-sm">
                        {item.sourceUrl?.startsWith("https://") && <a className="text-action" href={item.sourceUrl} target="_blank" rel="noreferrer">Open posting</a>}
                        {item.resumeVersion && (
                          <button type="button" className="text-action" onClick={() => {
                            if (item.resumeVersion) onOpenVersion(item.resumeVersion.resumeId, item.resumeVersion.id);
                          }}>Open attached resume</button>
                        )}
                      </div>
                      <Details item={item} onSave={(details) => {
                        setData((previous) => previous && ({
                          ...previous,
                          items: previous.items.map((entry) => entry.jobId === item.jobId ? { ...entry, ...details } : entry),
                        }));
                      }} />
                      <p className="mt-3 text-xs text-muted">Updated {new Date(item.updatedAt).toLocaleDateString()}</p>
                    </li>
                  ))}
                </ul>
              )}
            </section>
          )}
        </>
      )}
    </>
  );
}
