# CareerPilot user guide

## Create your profile

1. Create an account or sign in. Start on **Overview** and use the sidebar to open each workspace.
2. Open **Resume → Upload resume** and upload a PDF or DOCX. Check the extracted text in **Resume preview**. If a scanned PDF yields little text, upload a text-based copy.
3. Click **Extract profile facts**. This sends the resume text to Gemini. Review the draft and confirm only the facts you recognize. CareerPilot uses confirmed skills in job matching.
4. Open **Profile** and check the confirmed facts and **Total work experience**. Enter your experience if you want it available for comparison with explicit requirements in job postings.

### Add LinkedIn data

- To link sign-in, open **Settings → Connect LinkedIn** and approve the request. This requires the local server to have LinkedIn OAuth configured. Use Settings to disconnect. If LinkedIn is your only sign-in method, set a password first.
- To enrich your profile, use **Profile → Import LinkedIn profile data**. Upload your LinkedIn data archive or supported CSV, preview the skills, positions, education, and projects, then confirm the rows you want to add. You can import your export without connecting LinkedIn sign-in.

## Discover and match jobs

- Open **Jobs** to browse live Greenhouse, Jobicy, and Himalayas postings. Narrow results by role, location, company, experience, skills, or source. If a source is unavailable, check its status on the page and retry.
- **View posting** opens the source listing. **Match this job** saves or opens the posting in the analysis workflow.
- For a job you already found, use **Analyze a posting**. Paste the title and description. For LinkedIn, you can also include the posting URL for attribution. The description is the input used for analysis.
- Discovery highlights confirmed skills mentioned in the posting. A detailed match compares your profile against explicit requirements and shows matches and gaps. The experience comparison depends on your profile experience and the requirements stated in the posting. Treat the match as guidance for deciding what to review before applying.

## Tailor and download a resume

1. For a single job, open the match and continue to **Resume**, or choose the saved job under **Tailor a resume**. Review the suggested ordering and compare it with the original.
2. For several jobs, select up to eight postings using **Select for tailoring**. Choose an uploaded resume under **Batch resume tailoring** and submit. Each posting has its own status. You can return to the batch after leaving the page while the server processes it.
3. Open a completed version in Resume Studio. Review the job-specific version, edit it if needed, and save your changes. Only include statements you can verify.
4. Download an individual PDF or choose **Download ready PDFs as ZIP** from the batch. The ZIP contains completed entries. Use the browser print view if the PDF font cannot display a character.

## Prepare and track

- **Interview** provides job-based practice questions. Write and save answers, then use the answer checklist during review.
- **Career Roadmap** turns job skill gaps into a four-week plan.
- **Tracker** records a saved job, its application stage, notes, and the resume version you used. Open the original posting to submit your application, then update the stage in CareerPilot.

## Troubleshooting

| Symptom | Where to check |
| --- | --- |
| The app cannot reach the backend | Check the Go terminal and run the health checks in the [README](../README.md#4-verify). Confirm that the Vite proxy and Go server use the same API port. |
| Go says `DATABASE_URL is required` | Export it in the terminal that starts Go. See [local setup](../README.md#local-setup). |
| Gemini asks for a key or reports a timeout | Check the backend environment and Go logs. After a timeout, wait for the indicated retry window before trying again. |
| LinkedIn rejects the redirect URL | Register the exact browser-facing callback from [LinkedIn setup](linkedin-and-batch.md#linkedin-sign-in). |
| The callback reaches CareerPilot but the log shows `401 invalid_client` | Check that the Go terminal has the active Client ID and Secret from the same LinkedIn app. Restart Go after exporting them. |
| You need a backend warning | Read the Go terminal or run `tail -f /tmp/careerpilot-go.log` if you started it using the README command. Share the warning line without credentials or full callback URLs. |

<img width="1712" height="1034" alt="image" src="https://github.com/user-attachments/assets/07cdb6b7-a7d6-4000-ab90-fdd41e494378" />

<img width="671" height="725" alt="image" src="https://github.com/user-attachments/assets/eed89c18-e7e8-4831-a675-7bd28140ba43" />

<img width="447" height="926" alt="image" src="https://github.com/user-attachments/assets/e2c82714-c2bf-4a3c-8ff9-116339110993" />

<img width="1383" height="764" alt="image" src="https://github.com/user-attachments/assets/6673da02-2717-4697-918e-10a87c41eb25" />

<img width="1654" height="645" alt="image" src="https://github.com/user-attachments/assets/2823e033-9f98-40a2-823b-9f9ad696b58d" />

