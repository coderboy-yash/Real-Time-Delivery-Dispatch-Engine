import { useEffect, useState } from "react";
import { parse } from "yaml";
import { Code } from "../ui/Code";
import { Badge } from "../ui/Panel";

// Renders the API reference straight from the OpenAPI spec the Jobs API
// serves (GET /v1/openapi.yaml) — the docs can't drift from the API, and a
// test keeps the spec in step with the served routes.

type Schema = {
  $ref?: string;
  type?: string;
  format?: string;
  description?: string;
  enum?: string[];
  example?: unknown;
  required?: string[];
  properties?: Record<string, Schema>;
  items?: Schema;
};
type Operation = {
  summary?: string;
  description?: string;
  operationId?: string;
  security?: unknown[];
  parameters?: ({ $ref?: string } & { name?: string; in?: string; required?: boolean; description?: string; schema?: Schema })[];
  requestBody?: { content?: Record<string, { schema?: Schema; example?: unknown }> };
  responses?: Record<string, { $ref?: string; description?: string }>;
};
type Spec = {
  info: { title: string; version: string; description?: string };
  servers?: { url: string }[];
  paths: Record<string, Record<string, Operation>>;
  components?: { schemas?: Record<string, Schema>; parameters?: Record<string, unknown>; responses?: Record<string, { description?: string }> };
};

const METHOD_TONE: Record<string, string> = {
  get: "text-sky-300 border-sky-400/40",
  post: "text-green-300 border-green-500/40",
  patch: "text-amber-300 border-amber-400/40",
};

export function ApiReference() {
  const [spec, setSpec] = useState<Spec | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    fetch("/v1/openapi.yaml")
      .then((r) => (r.ok ? r.text() : Promise.reject(new Error(`HTTP ${r.status}`))))
      .then((t) => setSpec(parse(t) as Spec))
      .catch((e) => setError(`Could not load the spec from the Jobs API: ${e}`));
  }, []);

  if (error) return <p className="text-[13px] text-amber-300">{error}</p>;
  if (!spec) return <p className="text-[13px] text-neutral-500">Loading the API spec…</p>;

  const resolve = (s?: Schema): Schema | undefined => {
    if (s?.$ref) return spec.components?.schemas?.[s.$ref.split("/").pop()!];
    return s;
  };
  const base = spec.servers?.[0]?.url ?? "";

  return (
    <div className="space-y-6">
      <div className="flex items-center gap-2 text-[12px] text-neutral-400">
        <Badge tone="neutral">OpenAPI 3.1</Badge> {spec.info.title} · v{spec.info.version} · base URL{" "}
        <code className="font-mono text-neutral-200">{base}</code> ·{" "}
        <a href="/v1/openapi.yaml" target="_blank" rel="noreferrer" className="text-red-300 underline underline-offset-2">
          download the spec
        </a>{" "}
        (import into Postman or a client generator)
      </div>

      {Object.entries(spec.paths).flatMap(([path, ops]) =>
        Object.entries(ops).map(([method, op]) => {
          const params = (op.parameters ?? []).map((p) =>
            p.$ref ? (spec.components?.parameters?.[p.$ref.split("/").pop()!] as typeof p) : p,
          );
          const body = op.requestBody?.content?.["application/json"];
          const bodySchema = resolve(body?.schema);
          const isPublic = Array.isArray(op.security) && op.security.length === 0;
          return (
            <section key={method + path} id={op.operationId} className="rounded-md border border-white/8 bg-[#141414]">
              <header className="flex items-center gap-3 border-b border-white/6 px-4 py-2.5">
                <span className={`rounded border px-1.5 py-px font-mono text-[11px] font-semibold uppercase ${METHOD_TONE[method] ?? "text-neutral-300 border-white/15"}`}>
                  {method}
                </span>
                <code className="font-mono text-[13px] text-neutral-100">{path}</code>
                <span className="text-[13px] text-neutral-400">{op.summary}</span>
                <span className="ml-auto">
                  {isPublic ? <Badge tone="neutral">no key</Badge> : <Badge tone="live">secret key</Badge>}
                </span>
              </header>
              <div className="space-y-3 px-4 py-3 text-[12px]">
                {op.description && <p className="whitespace-pre-line text-neutral-400">{op.description}</p>}

                {params.length > 0 && (
                  <Fields
                    title="Parameters"
                    rows={params.map((p) => ({
                      name: p.name ?? "",
                      where: p.in,
                      type: p.schema?.type ?? "",
                      required: !!p.required,
                      description: p.description,
                    }))}
                  />
                )}

                {bodySchema?.properties && (
                  <Fields
                    title="Request body (JSON)"
                    rows={Object.entries(bodySchema.properties).map(([name, s]) => {
                      const r = resolve(s);
                      return {
                        name,
                        type: s.$ref ? s.$ref.split("/").pop()! : (r?.type ?? ""),
                        required: (bodySchema.required ?? []).includes(name),
                        description: [r?.description, r?.enum && `one of: ${r.enum.join(", ")}`].filter(Boolean).join(" "),
                      };
                    })}
                  />
                )}

                <div>
                  <div className="mb-1 text-[11px] uppercase tracking-wider text-neutral-500">Responses</div>
                  <ul className="space-y-0.5">
                    {Object.entries(op.responses ?? {}).map(([code, r]) => (
                      <li key={code} className="flex gap-3">
                        <span className={`w-10 font-mono ${code.startsWith("2") ? "text-green-400" : "text-amber-300"}`}>{code}</span>
                        <span className="text-neutral-400">
                          {r.$ref ? spec.components?.responses?.[r.$ref.split("/").pop()!]?.description : r.description}
                        </span>
                      </li>
                    ))}
                  </ul>
                </div>

                {body?.example !== undefined && (
                  <Code label="example request">{`curl -X ${method.toUpperCase()} ${base}${path} \\
  -H "Authorization: Bearer $SECRET_KEY" \\
  -d '${JSON.stringify(body.example)}'`}</Code>
                )}
              </div>
            </section>
          );
        }),
      )}

      <section>
        <h3 className="mb-2 text-[13px] font-semibold text-neutral-100">Schemas</h3>
        <div className="grid grid-cols-2 gap-3">
          {Object.entries(spec.components?.schemas ?? {}).map(([name, s]) => (
            <div key={name} className="rounded border border-white/8 bg-[#141414] p-3">
              <div className="mb-1 font-mono text-[12px] text-neutral-100">{name}</div>
              {s.description && <p className="mb-1 whitespace-pre-line text-[11px] text-neutral-500">{s.description}</p>}
              {s.enum && <p className="font-mono text-[11px] text-neutral-400">{s.enum.join(" · ")}</p>}
              {s.properties && (
                <ul className="space-y-0.5 font-mono text-[11px]">
                  {Object.entries(s.properties).map(([p, ps]) => (
                    <li key={p}>
                      <span className="text-neutral-200">{p}</span>
                      <span className="text-neutral-500">: {ps.$ref ? ps.$ref.split("/").pop() : ps.type}</span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}

function Fields(props: { title: string; rows: { name: string; where?: string; type: string; required: boolean; description?: string }[] }) {
  return (
    <div>
      <div className="mb-1 text-[11px] uppercase tracking-wider text-neutral-500">{props.title}</div>
      <table className="w-full text-left">
        <tbody>
          {props.rows.map((r) => (
            <tr key={r.name} className="border-t border-white/4 align-top">
              <td className="w-48 py-1 font-mono text-neutral-100">
                {r.name}
                {r.required && <span className="ml-1 text-red-400">*</span>}
              </td>
              <td className="w-32 py-1 font-mono text-neutral-500">
                {r.type}
                {r.where && <span className="ml-1 text-neutral-600">({r.where})</span>}
              </td>
              <td className="py-1 text-neutral-400">{r.description}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
