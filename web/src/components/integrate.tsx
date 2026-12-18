import { useState } from "react";
import { AlertTriangle } from "lucide-react";
import { api, type Application, type IssuedCredential } from "../lib/api";
import { useQuery } from "../lib/hooks";
import { CopyButton, JsonView, Modal, Tabs } from "./ui";

type Lang = "curl" | "batch" | "webhook" | "node" | "go";

export function usePublicUrl() {
  const q = useQuery("config", () => api.get<{ public_url: string }>("/config"));
  return q.data?.public_url || window.location.origin;
}

export function exampleEnvelope(slug: string) {
  return {
    id: "evt-001",
    source: slug,
    event_type: "experiment.completed",
    schema_version: "1.0",
    occurred_at: new Date().toISOString().replace(/\.\d+Z$/, "Z"),
    subject: { type: "experiment", id: "exp-001" },
    outcome: { status: "failed" },
    summary: "Redis outage experiment failed",
    metadata: {},
    payload: {},
    links: [],
  };
}

/** Copy-pasteable snippets for sending events to Orbit. */
export function IntegrationSnippets({ app, apiKey }: { app: Pick<Application, "slug" | "integration_type">; apiKey?: string }) {
  const base = usePublicUrl();
  const key = apiKey ?? "$ORBIT_KEY";
  const [lang, setLang] = useState<Lang>(app.integration_type === "webhook" ? "webhook" : app.integration_type === "sdk" ? "node" : "curl");
  const env = JSON.stringify(exampleEnvelope(app.slug), null, 2);
  const keyHeader = apiKey ? key : "$ORBIT_KEY";

  const snippets: Record<Lang, string> = {
    curl: `curl -X POST ${base}/api/v1/events \\
  -H "Authorization: Bearer ${keyHeader}" \\
  -H "Content-Type: application/json" \\
  -d '${env.replace(/'/g, "'\\''")}'`,
    batch: `curl -X POST ${base}/api/v1/events/batch \\
  -H "Authorization: Bearer ${keyHeader}" \\
  -H "Content-Type: application/json" \\
  -d '{"events": [
    {"id": "evt-002", "event_type": "test_suite.completed", "outcome": {"status": "passed"}},
    {"id": "evt-003", "event_type": "fault.injected", "subject": {"type": "experiment", "id": "exp-002"}}
  ]}'`,
    webhook: `# Any JSON body is accepted. Bodies that are not an Orbit envelope are
# wrapped: the body becomes the payload, the event type comes from the header.
curl -X POST "${base}/api/v1/webhooks" \\
  -H "X-Orbit-Key: ${keyHeader}" \\
  -H "X-Orbit-Event-Type: deployment.finished" \\
  -H "X-Orbit-Event-Id: delivery-1234" \\
  -H "Content-Type: application/json" \\
  -d '{"service": "checkout", "status": "ok"}'

# Senders that cannot set headers may pass the key as ?key=… instead.`,
    node: `// Node 18+ — no dependencies
const ORBIT_URL = "${base}";
const ORBIT_KEY = process.env.ORBIT_KEY; // ${apiKey ? "the key shown above" : "orb_…"}

export async function sendToOrbit(event) {
  const res = await fetch(\`\${ORBIT_URL}/api/v1/events\`, {
    method: "POST",
    headers: { "Authorization": \`Bearer \${ORBIT_KEY}\`, "Content-Type": "application/json" },
    body: JSON.stringify({ source: "${app.slug}", schema_version: "1.0", ...event }),
  });
  if (res.status === 202 || res.status === 200) return res.json(); // accepted | duplicate
  throw new Error(\`Orbit rejected event: \${res.status} \${await res.text()}\`);
}

await sendToOrbit({
  id: crypto.randomUUID(),            // reuse the same id when retrying
  event_type: "experiment.completed",
  occurred_at: new Date().toISOString(),
  subject: { type: "experiment", id: "exp-001" },
  outcome: { status: "failed" },
});`,
    go: `// Using Orbit's Go SDK (sdk/go/orbit in the Orbit repository)
client := orbit.New("${base}", os.Getenv("ORBIT_KEY"))

res, err := client.Send(ctx, orbit.Event{
    ID:         "evt-001",            // reuse the same id when retrying
    Type:       "experiment.completed",
    OccurredAt: time.Now(),
    Subject:    &orbit.Subject{Type: "experiment", ID: "exp-001"},
    Outcome:    &orbit.Outcome{Status: "failed"},
    Summary:    "Redis outage experiment failed",
})`,
  };

  return (
    <div>
      <Tabs
        value={lang}
        onChange={setLang}
        tabs={[
          { value: "curl", label: "cURL" },
          { value: "batch", label: "Batch" },
          { value: "webhook", label: "Webhook" },
          { value: "node", label: "Node.js" },
          { value: "go", label: "Go SDK" },
        ]}
      />
      <div style={{ position: "relative" }}>
        <div style={{ position: "absolute", top: 6, right: 6 }}>
          <CopyButton text={snippets[lang]} />
        </div>
        <pre className="json">{snippets[lang]}</pre>
      </div>
    </div>
  );
}

export function EnvelopeReference({ slug }: { slug: string }) {
  return (
    <div className="stack" style={{ gap: 10 }}>
      <p className="muted" style={{ margin: 0 }}>
        Only <code>event_type</code> is required. Orbit normalises the common attributes below and stores the whole envelope unchanged, unknown
        attributes included.
      </p>
      <div className="table-wrap card">
        <table className="table">
          <thead>
            <tr>
              <th>Attribute</th>
              <th>Notes</th>
            </tr>
          </thead>
          <tbody>
            {[
              ["event_type", "Required. Dot-separated, e.g. job.completed. The first segment is the default category."],
              ["id", "Your event id; used for deduplication. Re-sending the same id is safe. Derived from the body if omitted."],
              ["source", `Optional. If present it must be "${slug}".`],
              ["occurred_at", "When it happened (RFC 3339 or unix time). Defaults to the time Orbit received it."],
              ["schema_version", 'Your schema version, default "1.0".'],
              ["category", "Optional override of the category."],
              ["subject", "The related resource: {type, id, name}."],
              ["outcome", 'Optional {status}. Words like passed / succeeded / failed / error are classified as success or failure; anything else is kept as-is.'],
              ["summary", "Short human-readable description."],
              ["metadata, payload", "Any JSON. Stored as-is."],
              ["links", 'Related URLs: [{rel, href, title}]. rel "report" also adds it to the Report Center.'],
            ].map(([k, v]) => (
              <tr key={k}>
                <td className="mono" style={{ whiteSpace: "nowrap" }}>
                  {k}
                </td>
                <td className="muted">{v}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <JsonView value={exampleEnvelope(slug)} />
    </div>
  );
}

/** Shown once, right after a key is generated. */
export function CredentialReveal({ app, credential, onClose }: { app: Application; credential: IssuedCredential; onClose: () => void }) {
  const [ack, setAck] = useState(false);
  return (
    <Modal
      wide
      title={`Ingestion key for ${app.name}`}
      description="Copy this key now and store it in your application's secrets. Orbit only keeps a hash — it cannot show the key again."
      onClose={() => ack && onClose()}
      footer={
        <button className="btn btn-primary" disabled={!ack} onClick={onClose}>
          Done
        </button>
      }
    >
      <div className="secret">
        <code>{credential.key}</code>
        <CopyButton text={credential.key} label="Copy key" />
      </div>
      <div className="callout warn">
        <AlertTriangle size={15} />
        <span>Anyone with this key can send events as {app.name}. If it leaks, regenerate it — the old key stops working immediately.</span>
      </div>
      <div>
        <div className="section-title" style={{ marginTop: 0 }}>
          Send a first event
        </div>
        <IntegrationSnippets app={app} apiKey={credential.key} />
      </div>
      <label className="check">
        <input type="checkbox" checked={ack} onChange={(e) => setAck(e.target.checked)} />I have stored the key somewhere safe
      </label>
    </Modal>
  );
}
