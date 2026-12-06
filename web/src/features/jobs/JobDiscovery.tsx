import { useEffect, useState, type FormEvent } from "react";
import { BatchTailoring, type BatchChoice } from "./BatchTailoring";
import { apiErrorMessage, request } from "../../lib/api";

type Job = {
  jobId?: string;
  title: string;
  company: string;
  location?: string;
  url: string;
  publishedAt?: string;
  preview?: string;
  matchedSkills: string[];
  confirmedSkillCount: number;
  minimumExperienceMonths?: number;
  compatibility?: { score: number; matchedWeight: number; totalWeight: number };
};

type Source = {
  name: string;
  status: "available" | "partial" | "unavailable";
  listings: number;
  jobs: Job[];
};

type Discovery = {
  needsSkills: boolean;
  fetchedAt?: string;
  sources: Source[];
};

const emptyFilters = { role: "", location: "", company: "", skill: "", years: "" };

function JobCard({ job, source, onMatch, selected, onSelect, selectionFull }: {
  job: Job; source: string; onMatch: () => void; selected: boolean; onSelect: () => void; selectionFull: boolean;
}) {
  return (
    <li className="flex min-w-0 flex-col rounded-xl border border-line bg-surface p-5 shadow-xs">
      <div className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
        <p className="text-sm font-medium text-muted">{job.company || source}</p>
        <span className="text-xs text-muted">{source === "LinkedIn (manual)" ? "LinkedIn · user supplied" : `${source} · live feed`}</span>
      </div>
      <h3 className="mt-2 wrap-anywhere text-lg leading-tight font-semibold tracking-tight">{job.title}</h3>
      {job.location && <p className="mt-2 text-sm text-muted">{job.location}</p>}
      <div className="mt-4">
        {job.compatibility && (
          <p className="mb-1 text-sm font-medium text-accent">{job.compatibility.score}% skill compatibility · {job.compatibility.matchedWeight} of {job.compatibility.totalWeight} weighted requirement points</p>
        )}
        <p className="text-xs font-medium text-muted">
          {job.confirmedSkillCount > 0 ? `${Math.round(job.matchedSkills.length * 100 / job.confirmedSkillCount)}% profile skill overlap · ${job.matchedSkills.length} of ${job.confirmedSkillCount} confirmed skills mentioned` : "Confirm profile skills to compare this job"}
        </p>
        {job.minimumExperienceMonths !== undefined && <p className="mt-1 text-xs text-muted">Overall minimum: {job.minimumExperienceMonths / 12} years</p>}
        <ul className="mt-2 flex flex-wrap gap-1.5" aria-label="Mentioned skills">
          {job.matchedSkills.map((skill) => (
            <li key={skill} className="max-w-full wrap-anywhere rounded-full bg-accent-soft px-2.5 py-1 text-xs font-medium text-accent">
              {skill}
            </li>
          ))}
        </ul>
      </div>
      <div className="mt-auto pt-5">
        {job.preview && (
          <details className="mb-3 border-t border-line pt-3 text-sm">
            <summary className="cursor-pointer font-medium">Posting preview</summary>
            <p className="mt-2 wrap-anywhere leading-relaxed text-muted">{job.preview}</p>
          </details>
        )}
        <label className="mb-3 flex items-center gap-2 text-sm">
          <input type="checkbox" checked={selected} disabled={!selected && selectionFull} onChange={onSelect} aria-label={`Select ${job.title} for batch tailoring`} />
          Select for tailoring
        </label>
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <button className="secondary text-sm" type="button" onClick={onMatch} aria-label={`Match this job: ${job.title}`}>
            Match this job
          </button>
          <a
            className="text-action text-sm"
            href={job.url}
            target="_blank"
            rel="noreferrer"
            aria-label={`View posting for ${job.title} on ${source}`}
          >
            View posting <span aria-hidden="true">↗</span>
          </a>
          {job.publishedAt && (
            <span className="ml-auto text-xs text-muted">Posted {new Date(job.publishedAt).toLocaleDateString()}</span>
          )}
        </div>
      </div>
    </li>
  );
}

export function JobDiscovery({
  profileRefresh,
  active,
  onOpenProfile,
  onMatch,
  onOpenVersion,
  onAddLinkedIn,
}: {
  profileRefresh: number;
  active: boolean;
  onOpenProfile: () => void;
  onMatch: (url: string, jobId?: string) => void;
  onOpenVersion: (resumeId: string, versionId: string, batchItemId: string) => void;
  onAddLinkedIn: () => void;
}) {
  const [filters, setFilters] = useState(emptyFilters);
  const [draft, setDraft] = useState(emptyFilters);
  const [sourceName, setSourceName] = useState("");
  const [result, setResult] = useState<Discovery | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);
  const [attempt, setAttempt] = useState(0);
  const [choices, setChoices] = useState<BatchChoice[]>([]);

  useEffect(() => {
    if (!active) return;
    const controller = new AbortController();
    setLoading(true);
    setError("");
    const query = new URLSearchParams(filters);
    request(`/jobs/discover?${query}`, { signal: controller.signal })
      .then((response) => response.json() as Promise<Discovery>)
      .then((result) => { if (!controller.signal.aborted) setResult(result); })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [active, filters, profileRefresh, attempt]);

  function search(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setFilters({
      role: draft.role.trim(), location: draft.location.trim(),
      company: draft.company.trim(), skill: draft.skill.trim(), years: draft.years,
    });
  }

  function setLocation(location: string) {
    const next = { ...draft, role: draft.role.trim(), location };
    setDraft(next);
    setFilters(next);
  }

  function clear() {
    setDraft(emptyFilters);
    setFilters(emptyFilters);
    setSourceName("");
  }

  const sources = result?.sources ?? [];
  const source = sources.find(({ name }) => name === sourceName);
  const visibleSources = source ? [source] : sources;
  const jobs = visibleSources.flatMap(({ jobs, name }) => jobs.map((job) => ({ job, name })));
  const visibleErrors = visibleSources.filter(({ status }) => status !== "available");

  return (
    <section aria-labelledby="discovery-heading">
      <h2 id="discovery-heading" className="sr-only">Job discovery</h2>
      <div className="rounded-xl border border-line bg-surface p-4 sm:p-5">
        <form onSubmit={search} className="grid items-end gap-3 sm:grid-cols-[1fr_1fr_auto]">
          <label className="min-w-0 text-sm font-medium">
            Role
            <input className="field" name="role" placeholder="e.g. Backend engineer" maxLength={100} value={draft.role} onChange={(event) => setDraft({ ...draft, role: event.target.value })} />
          </label>
          <label className="min-w-0 text-sm font-medium">
            Location
            <input className="field" name="location" placeholder="e.g. Bengaluru" maxLength={100} value={draft.location} onChange={(event) => setDraft({ ...draft, location: event.target.value })} />
          </label>
          <button type="submit" className="primary min-h-11" disabled={loading}>Search jobs</button>
        </form>
        <details className="mt-3 text-sm">
          <summary className="cursor-pointer font-medium">Company, experience, and skills filters</summary>
          <form className="mt-3 grid items-end gap-3 sm:grid-cols-3" onSubmit={search}>
            <label>Company<input className="field" maxLength={100} value={draft.company} onChange={(event) => setDraft({ ...draft, company: event.target.value })} /></label>
            <label>Skill mentioned<input className="field" maxLength={100} value={draft.skill} onChange={(event) => setDraft({ ...draft, skill: event.target.value })} /></label>
            <label>Maximum required years<input className="field" type="number" min={0} max={60} value={draft.years} onChange={(event) => setDraft({ ...draft, years: event.target.value })} /></label>
            <button type="submit" className="secondary" disabled={loading}>Apply filters</button>
          </form>
        </details>
        <div className="mt-4 flex flex-wrap items-center gap-2" aria-label="Quick location filters" role="group">
          {["Remote", "India"].map((location) => (
            <button key={location} type="button" className="filter-button" aria-pressed={filters.location === location} onClick={() => setLocation(filters.location === location ? "" : location)}>
              {location}
            </button>
          ))}
          {(Object.values(draft).some(Boolean) || Object.values(filters).some(Boolean) || sourceName) && (
            <button className="text-action ml-1 text-xs" type="button" onClick={clear}>Clear filters</button>
          )}
        </div>
      </div>
      <button type="button" className="text-action mt-3 text-sm" onClick={onAddLinkedIn}>Add a LinkedIn job manually</button>
      <BatchTailoring choices={choices} active={active} onClear={() => setChoices([])} onOpenVersion={onOpenVersion} onOpenResume={onOpenProfile} />
      {loading && <p role="status" className="mt-5 text-sm text-muted">Checking job sources…</p>}
      {error && (
        <div className="mt-5 rounded-xl border border-line bg-panel p-4">
          <p role="alert" className="text-sm text-error">{error}</p>
          <button className="text-action mt-2 text-sm" type="button" onClick={() => setAttempt((value) => value + 1)}>Retry</button>
        </div>
      )}
      {!loading && !error && result?.needsSkills && (
        <div className="mt-5 rounded-xl border border-line p-5">
          <p className="font-medium">Add skills to see recommendations</p>
          <p className="mt-1 text-sm text-muted">Open your profile and confirm at least one skill from a resume.</p>
          <button className="text-action mt-3 text-sm" type="button" onClick={onOpenProfile}>Open Resume</button>
        </div>
      )}
      {sources.length > 0 && !error && (
        <div className="mt-7" aria-busy={loading}>
          <div className="flex flex-wrap gap-2" aria-label="Filter by job source" role="group">
            <button className="filter-button" type="button" aria-pressed={!source} onClick={() => setSourceName("")}>
              All sources <span>{sources.reduce((count, source) => count + source.jobs.length, 0)}</span>
            </button>
            {sources.map(({ name, jobs }) => (
              <button className="filter-button" type="button" key={name} aria-pressed={source?.name === name} onClick={() => setSourceName(name)}>
                {name} <span>{jobs.length}</span>
              </button>
            ))}
          </div>
          <div className="mt-4 flex flex-wrap justify-between gap-x-4 gap-y-1 text-xs text-muted">
            <p aria-live="polite">{jobs.length} {jobs.length === 1 ? "recommendation" : "recommendations"}</p>
            {result?.fetchedAt && <p>Sources checked {new Date(result.fetchedAt).toLocaleString()}</p>}
          </div>
          {source?.name === "Greenhouse" && <p className="mt-2 text-xs text-muted">Rubrik and MongoDB career boards</p>}
          {visibleErrors.map(({ name, status }) => (
            <p key={name} className="mt-2 text-sm text-muted">
              {status === "unavailable" ? `${name} is temporarily unavailable.` : `Some ${name} listings could not be loaded.`}
            </p>
          ))}
          {jobs.length > 0 ? (
            <ul className="mt-4 grid gap-3 md:grid-cols-2">
              {jobs.map(({ job, name }) => {
                const key = job.jobId || job.url;
                return <JobCard key={`${name}:${key}`} job={job} source={name}
                  onMatch={() => onMatch(job.url, job.jobId)}
                  selected={choices.some((choice) => choice.key === key)} selectionFull={choices.length >= 8}
                  onSelect={() => setChoices((previous) => previous.some((choice) => choice.key === key)
                    ? previous.filter((choice) => choice.key !== key)
                    : previous.length < 8 ? [...previous, { key, title: job.title, jobId: job.jobId, url: job.url }] : previous)}
                />;
              })}
            </ul>
          ) : !loading && visibleSources.some(({ status }) => status !== "unavailable") && (
            <p className="mt-4 rounded-xl border border-line p-5 text-sm text-muted">
              No listings matched your skills and filters across {visibleSources.reduce((count, item) => count + item.listings, 0)} checked.
            </p>
          )}
        </div>
      )}
    </section>
  );
}
