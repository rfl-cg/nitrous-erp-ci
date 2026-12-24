import { useQuery } from "@tanstack/react-query";
import { useState, type InputHTMLAttributes } from "react";
import { api } from "../../lib/session";
import { Field, Input, Select } from "../../ui/ui";
import { numeroAte } from "../../lib/numeros";
import { ehIOS } from "../../lib/ios";

/** Filtro por um campo extra «filtrável» (um campo e um valor): o mesmo em Clientes e nas Oportunidades do CRM (CRM-G15). */
export type FiltroCampo = { id: string; valor: string };
export const paresCampo = (f: FiltroCampo | null) => (f && f.id && f.valor ? [`${f.id}:${f.valor}`] : undefined);
/** Número guardado (vem como número da API) em pt-BR, com todas as casas: 1000 → «1.000»; 1.234 → «1,234». */
const numeroExtra = (n: number) => numeroAte(n, 20);
/** O valor de um campo extra como texto para exibir (número, sim/não, lista múltipla, vazio). Texto sai como está. */
export const textoExtra = (v: unknown) => (v === undefined || v === null || v === "" ? "—" : typeof v === "number" ? numeroExtra(v) : typeof v === "boolean" ? (v ? "Sim" : "Não") : Array.isArray(v) ? v.join("; ") : String(v));

/** Entrada de campo extra numérico. O número guardado aparece em pt-BR; o texto digitado fica como foi escrito, porque o servidor
 * o lê como o filtro («1.000» é mil). Em foco o número sai sem o ponto de milhar: editar não muda o valor sem querer. */
export function EntradaNumeroExtra({ valor, onChange, ...props }: { valor: unknown; onChange: (v: string) => void } & Omit<InputHTMLAttributes<HTMLInputElement>, "value" | "onChange">) {
  const [foco, setFoco] = useState(false);
  const texto = typeof valor !== "number" ? String(valor ?? "") : foco ? numeroExtra(valor).replaceAll(".", "") : numeroExtra(valor);
  // o teclado decimal do iPhone e do iPad não tem «-», e o campo aceita negativo
  return <Input {...props} inputMode={ehIOS() ? "text" : "decimal"} value={texto} onChange={(e) => onChange(e.target.value)} onFocus={() => setFoco(true)} onBlur={() => setFoco(false)} />;
}
type Entidade = "cliente" | "fornecedor" | "transportadora" | "funcionario" | "oportunidade" | "prospeccao" | "lancamento";

export const useCamposExtras = (entidade: Entidade, ligado = true) =>
  useQuery({ queryKey: ["campos-extras", entidade], staleTime: 60_000, enabled: ligado, queryFn: () => api.call(api.client.GET("/campos-extras", { params: { query: { entidade } } })) });

type Definicao = { tipo: string; opcoes: string[] };
/** As escolhas de um campo extra (sim/não e listas); null = o valor é digitado. */
export const opcoesCampoExtra = (c: Definicao) =>
  c.tipo === "sim_nao" ? [{ value: "sim", label: "Sim" }, { value: "nao", label: "Não" }] : c.tipo === "lista" || c.tipo === "multipla" ? c.opcoes.map((o) => ({ value: o, label: o })) : null;

/** O valor do filtro por um campo extra: escolha (sim/não e listas) ou texto. `data` = o campo de data usa o calendário. */
export function ValorCampoExtra({ campo, valor, onChange, data = false, vazio = "Qualquer", rotulo = "Valor do campo" }: { campo: Definicao; valor: string; onChange: (v: string) => void; data?: boolean; vazio?: string; rotulo?: string }) {
  const fixas = opcoesCampoExtra(campo);
  // um filtro salvo pode trazer um pedaço que não é uma das escolhas: ele continua à vista (o servidor o trata como «contém»)
  const opcoes = fixas && valor && !fixas.some((o) => o.value === valor) ? [...fixas, { value: valor, label: fixas.some((o) => o.value.toLowerCase() === valor.toLowerCase()) ? valor : `Contém «${valor}»` }] : fixas;
  return opcoes ? (
    <Select value={valor} onChange={(e) => onChange(e.target.value)} options={opcoes} placeholder={vazio} aria-label={rotulo} data-testid="filtro-valor" />
  ) : (
    <Input type={data && campo.tipo === "data" ? "date" : "text"} value={valor} onChange={(e) => onChange(e.target.value)} inputMode={campo.tipo === "numero" ? "decimal" : undefined} aria-label={rotulo} data-testid="filtro-valor" />
  );
}

/** `todos` = a lista filtra por qualquer campo, sem a marca «filtrável» (lançamentos: o filtro é «contém», e o editor promete a busca avançada). */
export function FiltroCampoExtra({ entidade, valor, onChange, ligado = true, todos = false }: { entidade: Entidade; valor: FiltroCampo | null; onChange: (f: FiltroCampo | null) => void; ligado?: boolean; todos?: boolean }) {
  const campos = (useCamposExtras(entidade, ligado).data ?? []).filter((c) => todos || c.filtravel);
  if (campos.length === 0) return null;
  const c = campos.find((x) => x.id === valor?.id);
  return (
    <>
      <Field label="Campo personalizado"><Select value={valor?.id ?? ""} onChange={(e) => onChange(e.target.value ? { id: e.target.value, valor: "" } : null)} options={campos.map((x) => ({ value: x.id, label: x.nome }))} placeholder="Sem filtro" aria-label="Filtrar por campo personalizado" data-testid="filtro-campo" /></Field>
      {c && <Field label="Valor"><ValorCampoExtra campo={c} data={todos} valor={valor!.valor} onChange={(v) => onChange({ id: c.id, valor: v })} /></Field>}
    </>
  );
}
