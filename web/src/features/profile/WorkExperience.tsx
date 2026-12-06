import { useEffect, useState, type FormEvent } from "react";
import { apiErrorMessage, request } from "../../lib/api";

export function WorkExperience({ onSaved, onBackToMatch }: {
  onSaved: () => void;
  onBackToMatch?: () => void;
}) {
  const [years, setYears] = useState("");
  const [months, setMonths] = useState("");
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [message, setMessage] = useState("");

  function showTotal(total: number | null) {
    setYears(total === null ? "" : String(Math.floor(total / 12)));
    setMonths(total === null ? "" : String(total % 12));
  }

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError("");
    request("/profile/experience", { signal: controller.signal })
      .then((response) => response.json() as Promise<{ months: number | null }>)
      .then(({ months }) => { if (!controller.signal.aborted) showTotal(months); })
      .catch((error: unknown) => { if (!controller.signal.aborted) setError(apiErrorMessage(error)); })
      .finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, []);

  async function save(total: number | null) {
    setBusy(true);
    setError("");
    setMessage("");
    try {
      const response = await request("/profile/experience", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ months: total }),
      });
      const result: { months: number | null } = await response.json();
      showTotal(result.months);
      setMessage(total === null ? "Experience total removed." : "Experience total saved.");
      onSaved();
    } catch (error) {
      setError(apiErrorMessage(error));
    } finally {
      setBusy(false);
    }
  }

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    void save(Number(years) * 12 + Number(months));
  }

  return (
    <section className="card mb-5 max-w-2xl" aria-labelledby="work-experience-heading">
      <h2 id="work-experience-heading" className="font-semibold">Total work experience</h2>
      <p className="mt-2 text-sm text-muted">Enter your total time worked. Count overlapping roles only once.</p>
      <form onSubmit={submit} className="mt-4 flex flex-wrap items-end gap-3">
        <label className="w-24 text-sm">
          Years
          <input className="field" type="number" min={0} max={60} step={1} disabled={loading || busy} value={years}
            onChange={(event) => { setYears(event.target.value); setMessage(""); }} />
        </label>
        <label className="w-24 text-sm">
          Months
          <input className="field" type="number" min={0} max={11} step={1} disabled={loading || busy} value={months}
            onChange={(event) => { setMonths(event.target.value); setMessage(""); }} />
        </label>
        <button className="primary min-h-11" type="submit" disabled={loading || busy || (!years && !months)}>Save experience</button>
        <button className="text-action py-2.5 text-sm" type="button" disabled={loading || busy || (!years && !months)} onClick={() => void save(null)}>Clear</button>
      </form>
      {error && <p role="alert" className="mt-3 text-sm text-error">{error}</p>}
      {message && <p role="status" className="mt-3 text-sm text-accent">{message}</p>}
      {onBackToMatch && <button className="text-action mt-3 text-sm" type="button" onClick={onBackToMatch}>Back to job match</button>}
    </section>
  );
}
