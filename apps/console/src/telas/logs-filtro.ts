// Filtros da central de registros: o que fica no endereço (#logs?periodo=7d&tipo=acessos), o que vai à API e os nomes de tela.
import { fmtDataHoraSeg, FUSO_BRASILIA, hojeISO, somaDias } from "../../../web/src/lib/datas.ts";
import { dec } from "../format";
import type { Fonte, Gravidade, NomeFonte } from "./logs.tipos";

export type Filtro = { q: string; area: string; empresa: string; periodo: string; tipo: string; gravidade: string };
export const SEM_FILTRO: Filtro = { q: "", area: "", empresa: "", periodo: "hoje", tipo: "", gravidade: "" };
export const POR_PAGINA = 50;
/** A API mostra até 5.000 registros por consulta (page × per_page). */
export const JANELA = 5000;

export function doEndereco() {
  const p = new URLSearchParams(location.hash.split("?")[1] ?? "");
  const filtro = { ...SEM_FILTRO };
  for (const k of Object.keys(filtro) as (keyof Filtro)[]) filtro[k] = p.get(k) ?? filtro[k];
  if (!PERIODOS.some(([v]) => v === filtro.periodo)) filtro.periodo = SEM_FILTRO.periodo;
  return { filtro, pagina: Math.min(JANELA / POR_PAGINA, Math.max(1, Math.trunc(Number(p.get("pagina"))) || 1)), vivo: p.get("vivo") !== "0" };
}

export function noEndereco(filtro: Filtro, pagina: number, vivo: boolean) {
  const p = new URLSearchParams();
  for (const [k, v] of Object.entries(filtro)) if (v !== SEM_FILTRO[k as keyof Filtro]) p.set(k, v);
  if (pagina > 1) p.set("pagina", String(pagina));
  if (!vivo) p.set("vivo", "0");
  history.replaceState(null, "", p.size ? "#logs?" + p : "#logs");
}

export const PERIODOS = [["1h", "Última hora"], ["hoje", "Hoje"], ["7d", "Últimos 7 dias"], ["30d", "Últimos 30 dias"]] as const;

const inicioDo = (periodo: string) =>
  periodo === "1h" ? new Date(Date.now() - 3600_000).toISOString() : somaDias(hojeISO(), periodo === "7d" ? -6 : periodo === "30d" ? -29 : 0);

/** Parâmetros da API. `janela` fixa o período ao sair da primeira página, para a lista não deslizar enquanto é folheada. */
export function consulta(f: Filtro, janela?: { de: string; ate: string }): URLSearchParams {
  const p = new URLSearchParams(janela ?? { de: inicioDo(f.periodo) });
  for (const k of ["q", "area", "empresa", "tipo", "gravidade"] as const) if (f[k].trim()) p.set(k, f[k].trim());
  return p;
}

// as áreas de internal/registros (a API não lista as áreas: só devolve as que têm erro)
export const AREAS: Record<string, string> = {
  cadastros: "Cadastros e produtos", compras: "Compras", plataforma: "Console do Nitrous", estoque: "Estoque", financeiro: "Financeiro e bancos",
  fiscal: "Fiscal", ia: "Inteligência artificial", outros: "Outros", seguranca: "Segurança e permissões", tarefas: "Tarefas e filas",
  integracoes: "Vendas online e integrações", vendas: "Vendas e entregas", mensagens: "WhatsApp, e-mail e Telegram",
};

export const TIPOS = [["", "Todos os tipos"], ["alteracoes", "Alterações"], ["acessos", "Acessos"], ["integracoes", "Integrações"], ["console", "Console"], ["tecnicos", "Técnicos"]] as const;
export const GRAVIDADES = [["", "Todas as gravidades"], ["erro", "Erros"], ["aviso", "Avisos"]] as const;
export const GRAVIDADE: Record<Gravidade, { rotulo: string; tom: "bad" | "warn" | "" }> = {
  erro: { rotulo: "Erro", tom: "bad" }, aviso: { rotulo: "Aviso", tom: "warn" }, info: { rotulo: "Informação", tom: "" },
};
export const TIPO: Record<string, string> = { alteracoes: "Alteração", acessos: "Acesso", integracoes: "Integração", console: "Console", tarefas: "Tarefa" };
/** Os nomes de ação, área, usuário e agente vêm da API; aqui ficam só os valores fechados que ela manda como código. */
export const RESULTADO: Record<string, string> = { ok: "Concluído", recusado: "Recusado", erro: "Erro", "": "Sem resultado" };
const FONTE: Record<Exclude<NomeFonte, "tecnicos">, string> = {
  alteracoes: "Alterações", acessos: "Acessos", integracoes: "Integrações", banco: "Avisos do banco", notas: "Eventos de notas fiscais",
  console: "Ações do console", eventos: "Eventos", entregas: "Entregas de eventos",
};
export const TECNICOS = "Registros técnicos ainda não são armazenados no servidor";

/** Fontes que falharam (os registros técnicos, que não existem, não são falha). */
export const falhas = (fontes: Fonte[]) => fontes.flatMap((f) => (f.disponivel || f.fonte === "tecnicos" ? [] : [{ nome: FONTE[f.fonte], motivo: f.motivo ?? "" }]));

/** O aviso do arquivo CSV traz o código da fonte: na tela sai o nome. */
export const avisoDoArquivo = (aviso: string) =>
  aviso.replace(/a fonte (\w+)/, (_, codigo: string) => (codigo in FONTE ? `a fonte «${FONTE[codigo as keyof typeof FONTE]}»` : "uma das fontes"));

export const quando = (iso: string) => fmtDataHoraSeg(iso, FUSO_BRASILIA);

/** Tempo desde o primeiro passo da operação. */
export function deslocamento(ms: number): string {
  if (ms < 1000) return `+${ms} ms`;
  if (ms < 60_000) return `+${dec(ms / 1000)} s`;
  return `+${dec(ms / 60_000)} min`;
}
