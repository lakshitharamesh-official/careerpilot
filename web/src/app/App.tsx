import { useCallback, useEffect, useState } from "react";
import { LinkedInSettings } from "../features/auth/LinkedIn";
import { AuthForm } from "../features/auth/AuthForm";
import { authErrorMessage, currentUser, signOut, type User } from "../features/auth/api";
import { InterviewPractice } from "../features/interview/InterviewPractice";
import { JobDiscovery } from "../features/jobs/JobDiscovery";
import { JobMatcher } from "../features/jobs/JobMatcher";
import { Overview } from "../features/overview/Overview";
import { LinkedInExport } from "../features/profile/LinkedInExport";
import { WorkExperience } from "../features/profile/WorkExperience";
import { CandidateProfile } from "../features/profile/CandidateProfile";
import { Roadmap } from "../features/roadmap/Roadmap";
import { Tracker } from "../features/tracker/Tracker";
import { ResumeUpload } from "../features/resume/ResumeUpload";

const views = [
  { id: "overview", label: "Overview" },
  { id: "profile", label: "Profile" },
  { id: "resume", label: "Resume" },
  { id: "jobs", label: "Jobs" },
  { id: "interview", label: "Interview" },
  { id: "roadmap", label: "Career Roadmap" },
  { id: "tracker", label: "Tracker" },
  { id: "settings", label: "Settings" },
] as const;

type View = typeof views[number]["id"];
type Theme = "system" | "light" | "dark";

function activeView(): View {
  return views.find(({ id }) => `#${id}` === window.location.hash)?.id ?? "overview";
}

function storedTheme(): Theme {
  const theme = localStorage.getItem("careerpilot-theme");
  return theme === "dark" || theme === "light" ? theme : "system";
}

function Brand() {
  return (
    <span className="inline-flex items-center gap-2.5 text-base font-semibold tracking-tight">
      <span aria-hidden="true" className="grid size-8 place-items-center rounded-[10px] bg-primary text-sm font-semibold text-white">C</span>
      CareerPilot
    </span>
  );
}

function PageHeading({ title, description }: { title: string; description: string }) {
  return (
    <div className="mb-6">
      <h1 className="text-3xl font-semibold tracking-tight sm:text-4xl">{title}</h1>
      <p className="mt-2 text-sm text-muted sm:text-base">{description}</p>
    </div>
  );
}

export function App() {
  const [linkedinResult] = useState(() => new URLSearchParams(window.location.search).get("linkedin") ?? "");
  const [user, setUser] = useState<User | null | undefined>(undefined);
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);
  const [signingOut, setSigningOut] = useState(false);
  const [profileRefresh, setProfileRefresh] = useState(0);
  const [overviewRefresh, setOverviewRefresh] = useState(0);
  const [view, setView] = useState<View>(activeView);
  const [jobView, setJobView] = useState<"discover" | "match">("discover");
  const [resumeTargetJob, setResumeTargetJob] = useState<string | null>(null);
  const [versionTarget, setVersionTarget] = useState<{ resumeId: string; versionId: string; batchItemId?: string } | null>(null);
  const [interviewVersionId, setInterviewVersionId] = useState<string | null>(null);
  const [trackerFocusJob, setTrackerFocusJob] = useState<string | null>(null);
  const clearVersionTarget = useCallback(() => setVersionTarget(null), []);
  const [experienceRefresh, setExperienceRefresh] = useState(0);
  const [experienceJobId, setExperienceJobId] = useState<string | null>(null);
  const [selectedSavedJobId, setSelectedSavedJobId] = useState<string | null>(null);
  const clearSelectedSavedJob = useCallback(() => setSelectedSavedJobId(null), []);
  const [manualLinkedIn, setManualLinkedIn] = useState(false);
  const [selectedPosting, setSelectedPosting] = useState<string | null>(null);
  const clearSelectedPosting = useCallback(() => setSelectedPosting(null), []);
  const [menuOpen, setMenuOpen] = useState(false);
  const [theme, setTheme] = useState<Theme>(storedTheme);

  useEffect(() => {
    const url = new URL(window.location.href);
    if (url.searchParams.has("linkedin")) {
      url.searchParams.delete("linkedin");
      window.history.replaceState(null, "", url);
    }
    let active = true;
    currentUser()
      .then((user) => { if (active) setUser(user); })
      .catch((error: unknown) => { if (active) setError(authErrorMessage(error)); });
    return () => { active = false; };
  }, [attempt]);

  useEffect(() => {
    function navigate() {
      setView(activeView());
      setMenuOpen(false);
      window.scrollTo({ top: 0 });
    }
    window.addEventListener("hashchange", navigate);
    return () => window.removeEventListener("hashchange", navigate);
  }, []);

  useEffect(() => {
    const preference = window.matchMedia("(prefers-color-scheme: dark)");
    function apply() {
      document.documentElement.dataset.theme = theme === "system" ? (preference.matches ? "dark" : "light") : theme;
    }
    localStorage.setItem("careerpilot-theme", theme);
    apply();
    preference.addEventListener("change", apply);
    return () => preference.removeEventListener("change", apply);
  }, [theme]);

  function openView(next: View) {
    setView(next);
    setMenuOpen(false);
    if (window.location.hash !== `#${next}`) window.location.hash = next;
    window.scrollTo({ top: 0 });
  }

  function openJobs(mode: "discover" | "match", jobId?: string) {
    if (jobId) setSelectedSavedJobId(jobId);
    setJobView(mode);
    openView("jobs");
  }

  async function logout() {
    setError("");
    setSigningOut(true);
    try {
      await signOut();
      setUser(null);
      setJobView("discover");
      setSelectedPosting(null);
      setManualLinkedIn(false);
      setResumeTargetJob(null);
      setVersionTarget(null);
      setTrackerFocusJob(null);
      setInterviewVersionId(null);
      setExperienceJobId(null);
      setSelectedSavedJobId(null);
      openView("overview");
    } catch (error) {
      setError(authErrorMessage(error));
    } finally {
      setSigningOut(false);
    }
  }

  if (!user) {
    return (
      <div className="min-h-dvh">
        <header className="border-b border-line bg-surface px-6 py-4 sm:px-10"><Brand /></header>
        <main className="mx-auto w-full max-w-md px-5 pt-12 sm:pt-20">
          {user === null ? (
            <div className="card sm:p-8"><AuthForm onAuthenticated={setUser} linkedinResult={linkedinResult} /></div>
          ) : error ? (
            <>
              <p role="alert" className="text-sm text-error">{error}</p>
              <button className="text-action mt-3 text-sm" type="button" onClick={() => { setError(""); setAttempt((value) => value + 1); }}>Retry</button>
            </>
          ) : (
            <p role="status" className="text-sm text-muted">Checking your session…</p>
          )}
        </main>
      </div>
    );
  }

  return (
    <div className="min-h-dvh lg:grid lg:grid-cols-[224px_minmax(0,1fr)]">
      <aside className="border-b border-line bg-surface px-5 py-4 lg:sticky lg:top-0 lg:flex lg:h-dvh lg:flex-col lg:border-r lg:border-b-0 lg:px-4 lg:py-6">
        <div className="flex items-center justify-between gap-3 lg:px-2">
          <a href="#overview" aria-label="CareerPilot overview" onClick={() => openView("overview")}><Brand /></a>
          <button type="button" className="secondary px-3 py-1.5 text-sm lg:hidden" aria-expanded={menuOpen}
            aria-controls="workspace-navigation" onClick={() => setMenuOpen((open) => !open)}>
            {menuOpen ? "Close" : "Menu"}
          </button>
        </div>
        <nav id="workspace-navigation" aria-label="Workspace" className={`${menuOpen ? "grid" : "hidden"} mt-4 grid-cols-2 gap-1 lg:mt-8 lg:grid lg:grid-cols-1`}>
          {views.map(({ id, label }) => (
            <a
              key={id}
              href={`#${id}`}
              className="workspace-link"
              aria-current={view === id ? "page" : undefined}
              onClick={() => openView(id)}
            >
              {label}
            </a>
          ))}
        </nav>
        <div className="mt-auto hidden min-w-0 border-t border-line px-2 pt-4 lg:block">
          <a href="#settings" className="block truncate text-xs text-muted hover:text-accent" onClick={() => openView("settings")} title={user.email}>{user.email}</a>
        </div>
      </aside>

      <main className="mx-auto w-full max-w-6xl min-w-0 px-5 pt-7 pb-16 sm:px-8 sm:pt-10 xl:px-12">
        {error && <p className="mb-4 text-sm text-error" role="alert">{error}</p>}
        {view === "overview" && (
          <Overview refresh={overviewRefresh} onResume={() => openView("resume")} onJobs={() => openJobs("discover")} onMatch={() => openJobs("match")} />
        )}
        <div hidden={view !== "profile"}>
          <PageHeading title="Profile" description="Review the facts you’ve confirmed from your resumes." />
          {view === "profile" && (
            <WorkExperience
              onSaved={() => setExperienceRefresh((value) => value + 1)}
              onBackToMatch={experienceJobId ? () => openJobs("match", experienceJobId) : undefined}
            />
          )}
          {view === "profile" && <LinkedInExport onConfirmed={() => {
            setProfileRefresh((value) => value + 1);
            setOverviewRefresh((value) => value + 1);
          }} />}
          <CandidateProfile refresh={profileRefresh} />
        </div>
        <div hidden={view !== "resume"}>
          <PageHeading title="Resume" description="Choose a resume and a saved job to check keywords, tailor a draft, and prepare for interviews." />
          <ResumeUpload
            active={view === "resume"}
            targetJobId={resumeTargetJob}
            onOpenMatch={(jobId) => openJobs("match", jobId)}
            onOpenTracker={(jobId) => { setTrackerFocusJob(jobId); openView("tracker"); }}
            onOpenInterview={(versionId) => { setInterviewVersionId(versionId); openView("interview"); }}
            versionTarget={versionTarget}
            onVersionOpened={clearVersionTarget}
            onUploaded={() => setOverviewRefresh((value) => value + 1)}
            onProfileChanged={() => {
              setProfileRefresh((value) => value + 1);
              setOverviewRefresh((value) => value + 1);
            }}
          />
        </div>
        <div hidden={view !== "jobs"}>
          <PageHeading title="Jobs" description="Discover roles based on your confirmed skills or analyze a specific posting." />
          <div className="mb-5 flex flex-wrap gap-2" role="group" aria-label="Jobs view">
            <button className="filter-button" type="button" aria-pressed={jobView === "discover"} onClick={() => setJobView("discover")}>Discover</button>
            <button className="filter-button" type="button" aria-pressed={jobView === "match"} onClick={() => setJobView("match")}>Match a job</button>
          </div>
          <div hidden={jobView !== "discover"}>
            <JobDiscovery
              profileRefresh={profileRefresh}
              active={view === "jobs" && jobView === "discover"}
              onOpenProfile={() => openView("resume")}
              onMatch={(url, jobId) => {
                setManualLinkedIn(false);
                if (!jobId) setSelectedPosting(url);
                openJobs("match", jobId);
              }}
              onAddLinkedIn={() => { setManualLinkedIn(true); openJobs("match"); }}
              onOpenVersion={(resumeId, versionId, batchItemId) => { setVersionTarget({ resumeId, versionId, batchItemId }); openView("resume"); }}
            />
          </div>
          <div hidden={jobView !== "match"} className="card max-w-2xl">
            <JobMatcher
              profileRefresh={profileRefresh}
              onMatchSaved={() => setOverviewRefresh((value) => value + 1)}
              selectedPosting={selectedPosting}
              onPostingLoaded={clearSelectedPosting}
              onTailorResume={(jobId) => { setResumeTargetJob(jobId); openView("resume"); }}
              onOpenProfile={(jobId) => { setExperienceJobId(jobId); openView("profile"); }}
              selectedSavedJobId={selectedSavedJobId}
              onSavedJobOpened={clearSelectedSavedJob}
              experienceRefresh={experienceRefresh}
              manualLinkedIn={manualLinkedIn}
            />
          </div>
        </div>

        {view === "settings" && (
          <>
            <PageHeading title="Settings" description="Manage your account and the way CareerPilot looks on this device." />
            <div className="grid gap-4 sm:grid-cols-2">
              <section className="card">
                <h2 className="font-semibold">Appearance</h2>
                <label className="mt-3 block text-sm">
                  Theme
                  <select className="field max-w-xs" value={theme} onChange={(event) => setTheme(event.target.value as Theme)}>
                    <option value="system">System</option>
                    <option value="light">Light</option>
                    <option value="dark">Dark</option>
                  </select>
                </label>
              </section>
              <section className="card">
                <h2 className="font-semibold">Account</h2>
                <p className="mt-2 wrap-anywhere text-sm text-muted">{user.email}</p>
                <button className="secondary mt-4 text-sm" type="button" onClick={logout} disabled={signingOut}>
                  {signingOut ? "Signing out…" : "Sign out"}
                </button>
              </section>
              <LinkedInSettings result={linkedinResult} />
            </div>
          </>
        )}

        {view === "tracker" && (
          <>
            <PageHeading title="Tracker" description="Track the roles you’re pursuing and update each application as it progresses." />
            <Tracker
              onOpenJobs={() => openJobs("discover")}
              focusedJobId={trackerFocusJob}
              onOpenVersion={(resumeId, versionId) => { setVersionTarget({ resumeId, versionId }); openView("resume"); }}
            />
          </>
        )}

        {view === "interview" && (
          <>
            <PageHeading title="Interview" description="Practice questions tied to a saved job and keep your answers for later." />
            <InterviewPractice key={interviewVersionId ?? "interview"} targetVersionId={interviewVersionId} onOpenResume={() => openView("resume")} />
          </>
        )}

        {view === "roadmap" && (
          <>
            <PageHeading title="Career Roadmap" description="Build a four-week plan around the skill gaps for a job you’re targeting." />
            <Roadmap onOpenMatch={(jobId) => openJobs("match", jobId)} />
          </>
        )}
      </main>
    </div>
  );
}
