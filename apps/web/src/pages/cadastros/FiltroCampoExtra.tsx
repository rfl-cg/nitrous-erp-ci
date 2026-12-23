import { useQuery } from "@tanstack/react-query";
import { api } from "../../lib/session";
import { Field, Input, Select } from "../../ui/ui";

/** Filtro por um campo extra «filtrável» (um campo e um valor): o mesmo em Clientes e nas Oportunidades do CRM (CRM-G15). */
export type FiltroCampo = { id: string; valor: string };
export const paresCampo = (f: FiltroCampo | null) => (f && f.id && f.valor ? [`${f.id}:${f.valor}`] : undefined);
/** O valor de um campo extra como texto para exibir (sim/não, lista múltipla, vazio). */
export const textoExtra = (v: unknown) => (v === undefined || v === null || v === "" ? "—" : typeof v === "boolean" ? (v ? "Sim" : "Não") : Array.isArray(v) ? v.join("; ") : String(v));
type Entidade = "cliente" | "fornecedor" | "transportadora" | "funcionario" | "oportunidade" | "prospeccao" | "lancamento";

export const useCamposExtras = (entidade: Entidade, ligado = true) =>
  useQuery({ queryKey: ["campos-extras", entidade], staleTime: 60_000, enabled: ligado, queryFn: () => api.call(api.client.GET("/campos-extras", { params: { query: { entidade } } })) });

/** `todos` = a lista filtra por qualquer campo, sem a marca «filtrável» (lançamentos: o filtro é «contém», e o editor promete a busca avançada). */
export function FiltroCampoExtra({ entidade, valor, onChange, ligado = true, todos = false }: { entidade: Entidade; valor: FiltroCampo | null; onChange: (f: FiltroCampo | null) => void; ligado?: boolean; todos?: boolean }) {
  const campos = (useCamposExtras(entidade, ligado).data ?? []).filter((c) => todos || c.filtravel);
  if (campos.length === 0) return null;
  const c = campos.find((x) => x.id === valor?.id);
  const opcoes = c?.tipo === "sim_nao" ? [{ value: "sim", label: "Sim" }, { value: "nao", label: "Não" }] : c && (c.tipo === "lista" || c.tipo === "multipla") ? c.opcoes.map((o) => ({ value: o, label: o })) : null;
  return (
    <>
      <Field label="Campo personalizado"><Select value={valor?.id ?? ""} onChange={(e) => onChange(e.target.value ? { id: e.target.value, valor: "" } : null)} options={campos.map((x) => ({ value: x.id, label: x.nome }))} placeholder="Sem filtro" aria-label="Filtrar por campo personalizado" data-testid="filtro-campo" /></Field>
      {c && <Field label="Valor">{opcoes ? <Select value={valor!.valor} onChange={(e) => onChange({ id: c.id, valor: e.target.value })} options={opcoes} placeholder="Qualquer" aria-label="Valor do campo" data-testid="filtro-valor" /> : <Input type={todos && c.tipo === "data" ? "date" : "text"} value={valor!.valor} onChange={(e) => onChange({ id: c.id, valor: e.target.value })} inputMode={c.tipo === "numero" ? "decimal" : undefined} aria-label="Valor do campo" data-testid="filtro-valor" />}</Field>}
    </>
  );
}
