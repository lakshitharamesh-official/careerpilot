# LinkedIn and batch resume setup

Run all PostgreSQL migrations in filename order. Existing local databases need
`009_linkedin_oidc.sql` and `010_resume_batches.sql` for this release.

## LinkedIn sign-in

Enable **Sign In with LinkedIn using OpenID Connect** for the LinkedIn developer
application. Register the exact browser-facing callback URL. The callback must
reach CareerPilot through the same frontend origin that started authorization.

Set these on the Go server:

- `LINKEDIN_CLIENT_ID` and `LINKEDIN_CLIENT_SECRET` from the developer application.
- `LINKEDIN_REDIRECT_URL` ending in `/api/v1/auth/linkedin/callback`. Use the same
  HTTPS origin as `PUBLIC_ORIGIN` in production. For local use, configure the
  loopback frontend callback URL if accepted by the developer application.

Existing email/password users sign in first and connect LinkedIn under Settings.
CareerPilot never links accounts based only on a matching email. A LinkedIn-only
account sets a password before disconnecting. CareerPilot does not store provider
access or refresh tokens.

Profile enrichment takes a user-provided LinkedIn data archive or supported CSV
files. The preview reads skills, positions, education, and projects. Only
selected rows go into the profile.

## Discovery and batch tailoring

Discovery combines public Greenhouse, Jobicy, and Himalayas feeds with LinkedIn
postings pasted by the user. LinkedIn posting links are stored as attribution and
are never fetched by the server. Discovery overlap shows how many of the user's
confirmed profile skills a posting mentions. Analyzed jobs can additionally show
weighted compatibility against explicit requirements.

Set `GEMINI_API_KEY` and optionally `GEMINI_MODEL`. Select up to eight jobs and
choose an uploaded resume. PostgreSQL allows up to two simultaneous
leases across worker processes. Each item can run up to three attempts, and
provider rate-limit delays are persisted in PostgreSQL. Completed items open in Resume Studio for
editing and side-by-side comparison. The PDF renderer uses an embedded font.
For characters outside its coverage use the browser print view.

Gemini selects the order of existing resume sections. CareerPilot constructs the
output from the original sections and rejects missing, duplicated, or unknown
section IDs. Job requirement evidence must appear in the posting text.
