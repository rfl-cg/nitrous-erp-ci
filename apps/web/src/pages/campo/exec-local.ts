// Execução no ponto de venda do cliente (CRM de campo, fase 3), sem sinal, em cima da fila do LX-00a (`lib/offline/fila`).
// O vendedor preenche o checklist e a pesquisa e fotografa a gôndola; o rascunho fica neste aparelho (meta) e, ao salvar ou concluir,
// entra na fila: primeiro a execução (POST /campo/execucoes, com o id gerado aqui) e depois cada foto (uma por item da fila, com o id da
// foto como chave). Repetir um envio nunca duplica: o servidor grava pelo id. As campanhas vêm na rota baixada de manhã (`rota.execucao`).
// LGPD: as fotos são só de produtos e prateleiras; a tela avisa para não fotografar pessoas.
import type { Schemas } from "@nitrous/api-client";
import { colecao, exigirGravado, meta, type Escopo } from "../../lib/offline/armazem";
import { novoId } from "../../lib/id";
import { decimalApi } from "../../lib/numeros";
import { reduzirFoto } from "../../lib/reduzir-foto";
import { enviarHttp, filaCampo, type ItemFila } from "../../lib/offline/fila";

export type Campanha = Schemas["CampanhaExec"];
export type ItemExec = Schemas["ItemExec"];
export type ExecucaoCorpo = Schemas["ExecucaoInput"];

export type RespostaLocal = { presenca?: "presente" | "ausente"; valor_num?: string; valor_texto?: string };
export type FotoLocal = { id: string; dataUrl: string; legenda: string; tirada_em: string; naFila?: boolean };
export type RascunhoExec = {
  id: string;
  campanha_id: string;
  cliente_id: string;
  cliente_nome: string;
  visita_id?: string;
  iniciada_em: string;
  respostas: Record<string, RespostaLocal>;
  fotos: FotoLocal[];
  nota: string;
};

export const MAX_FOTOS = 8;
/** O teto do servidor por foto (600 KB, o mesmo do CHECK da tabela). */
export const MAX_BYTES_FOTO = 600 * 1024;
const bytesDe = (url: string) => Math.floor(((url.length - url.indexOf(",") - 1) * 3) / 4);

/**
 * Reduz a foto para caber no teto do servidor: tenta o padrão e, se passar de 600 KB (ou se o aparelho devolveu o arquivo cru, sem reduzir),
 * refaz com lado e qualidade menores. Sem conseguir, devolve `null` e a tela diz o que fazer.
 */
export async function fotoParaFila(arquivo: File): Promise<string | null> {
  for (const [lado, qualidade] of [[1280, 0.72], [1024, 0.6], [800, 0.5], [640, 0.42]] as const) {
    const url = await reduzirFoto(arquivo, lado, qualidade);
    if (url.startsWith("data:image/jpeg") && bytesDe(url) <= MAX_BYTES_FOTO) return url;
  }
  return null;
}
const rasc = (e: Escopo, cliente: string, campanha: string) => meta<RascunhoExec>(`exec:${cliente}:${campanha}`, e);

/** O id da última execução concluída do cliente na campanha: o rascunho com ele já foi entregue à fila e não volta. */
const concluida = (e: Escopo, cliente: string, campanha: string) => meta<string>(`exec-concluida:${cliente}:${campanha}`, e);

// Ler, gravar e apagar o rascunho acontecem na ordem em que foram pedidos: nenhuma gravação atrasada passa na frente de um apagar.
let anterior: Promise<unknown> = Promise.resolve();
function naVez<T>(f: () => Promise<T>): Promise<T> {
  const p = anterior.then(f);
  // melhor-esforço: a falha chega a quem pediu (p); aqui ela só não pode travar o próximo da fila
  anterior = p.catch(() => undefined);
  return p;
}

/** Aparelho que concluiu antes de haver o registro acima: a conclusão do rascunho, com todas as fotos dele, ainda está na fila. */
async function conclusaoNaFila(e: Escopo, r: RascunhoExec) {
  const itens = await filaCampo(e).listar();
  const corpo = (i: ItemFila) => i.corpo as ExecucaoCorpo;
  return itens.some((i) => i.tipo === "execucao" && corpo(i).id === r.id && corpo(i).status === "concluida")
    && r.fotos.every((f) => f.naFila || itens.some((i) => i.idempotency_key === f.id));
}

export const lerRascunho = (e: Escopo, cliente: string, campanha: string) => naVez(async () => {
  const r = await rasc(e, cliente, campanha).ler();
  if (!r || (r.id !== (await concluida(e, cliente, campanha).ler()) && !(await conclusaoNaFila(e, r)))) return r;
  await rasc(e, cliente, campanha).apagar();
  return undefined;
});
export const gravarRascunho = (e: Escopo, r: RascunhoExec) => naVez(async () =>
  (await concluida(e, r.cliente_id, r.campanha_id).ler()) === r.id ? false : rasc(e, r.cliente_id, r.campanha_id).gravar(r));
export const apagarRascunho = (e: Escopo, r: Pick<RascunhoExec, "cliente_id" | "campanha_id">) => naVez(() => rasc(e, r.cliente_id, r.campanha_id).apagar());
const encerrarRascunho = (e: Escopo, r: RascunhoExec) => naVez(async () => {
  await concluida(e, r.cliente_id, r.campanha_id).gravar(r.id);
  await rasc(e, r.cliente_id, r.campanha_id).apagar();
});

/**
 * O check-in foi descartado: a execução dele (guardada ou na fila) continua, sem a ligação com a visita, que não vai existir no sistema
 * (o servidor recusaria a execução para sempre).
 */
export async function soltarVisitaDaExecucao(e: Escopo, visitaId: string): Promise<void> {
  const f = filaCampo(e);
  for (const i of await f.listar()) {
    const corpo = i.corpo as ExecucaoCorpo;
    if (i.tipo === "execucao" && corpo.visita_id === visitaId) exigirGravado(await f.atualizar(i.id, { corpo: { ...corpo, visita_id: undefined }, idempotency_key: novoId(), estado: "pendente", erro: undefined, proxima_em: 0 }), "o envio");
  }
  await naVez(async () => {
    for (const r of await colecao<RascunhoExec>("meta", e).listar()) if (r?.visita_id === visitaId && r.campanha_id) await rasc(e, r.cliente_id, r.campanha_id).gravar({ ...r, visita_id: undefined });
  });
}

export function novoRascunho(campanha: string, cliente: { id: string; nome: string }, visita?: string): RascunhoExec {
  return { id: novoId(), campanha_id: campanha, cliente_id: cliente.id, cliente_nome: cliente.nome, visita_id: visita, iniciada_em: new Date().toISOString(), respostas: {}, fotos: [], nota: "" };
}

export const novaFoto = (dataUrl: string, legenda = ""): FotoLocal => ({ id: novoId(), dataUrl, legenda, tirada_em: new Date().toISOString() });

/** Itens obrigatórios ainda sem resposta (o servidor confere de novo na conclusão). */
export function faltando(c: Campanha, r: RascunhoExec): ItemExec[] {
  return c.itens.filter((i) => i.obrigatorio && !respondido(i, r.respostas[i.id]));
}

export function respondido(i: ItemExec, x: RespostaLocal | undefined): boolean {
  if (!x) return false;
  if (i.tipo === "presenca") return !!x.presenca;
  if (i.tipo === "preco" || i.tipo === "numero") return !!x.valor_num?.trim();
  return !!x.valor_texto;
}

/** Quantos itens de presença estão ausentes e quantos ainda sem resposta (a mesma conta do servidor). */
export function contas(c: Campanha, r: RascunhoExec) {
  const pres = c.itens.filter((i) => i.tipo === "presenca");
  return { total: pres.length, ausentes: pres.filter((i) => r.respostas[i.id]?.presenca === "ausente").length, respondidos: pres.filter((i) => r.respostas[i.id]?.presenca).length };
}

export function corpoExecucao(c: Campanha, r: RascunhoExec, status: "rascunho" | "concluida"): ExecucaoCorpo {
  const respostas = c.itens
    .filter((i) => respondido(i, r.respostas[i.id]))
    .map((i) => {
      const x = r.respostas[i.id]!;
      return { item_id: i.id, presenca: i.tipo === "presenca" ? x.presenca : undefined, valor_num: i.tipo === "preco" || i.tipo === "numero" ? decimalApi(x.valor_num!) : undefined, valor_texto: i.tipo === "escolha" || i.tipo === "sim_nao" ? x.valor_texto : undefined };
    });
  return { id: r.id, campanha_id: r.campanha_id, cliente_id: r.cliente_id, visita_id: r.visita_id, status, iniciada_em: r.iniciada_em, concluida_em: status === "concluida" ? new Date().toISOString() : undefined, nota: r.nota.trim() || undefined, respostas };
}

/**
 * Guarda na fila a execução e as fotos que ainda não subiram (a execução primeiro: a fila sobe em ordem). Rascunho: o que já foi para a fila
 * fica marcado e o rascunho continua no aparelho. Concluída: o rascunho local é apagado.
 */
export async function enfileirarExecucao(e: Escopo, c: Campanha, r: RascunhoExec, status: "rascunho" | "concluida", cliente_nome?: string): Promise<RascunhoExec> {
  const f = filaCampo(e);
  const _cliente_nome = cliente_nome ?? r.cliente_nome; // só para a folha de sincronização (execução e fotos)
  await f.enfileirar({ tipo: "execucao", metodo: "POST", caminho: "/campo/execucoes", corpo: { ...corpoExecucao(c, r, status), _cliente_nome }, idempotency_key: novoId() });
  const fotos: FotoLocal[] = [];
  for (const foto of r.fotos) {
    if (!foto.naFila) {
      await f.enfileirar({ tipo: "execucao-foto", metodo: "POST", caminho: `/campo/execucoes/${r.id}/fotos/${foto.id}`, corpo: { foto: foto.dataUrl, legenda: foto.legenda || undefined, tirada_em: foto.tirada_em, _cliente_nome }, idempotency_key: foto.id });
    }
    fotos.push({ ...foto, naFila: true });
  }
  const novo = { ...r, fotos };
  if (status === "concluida") await encerrarRascunho(e, r);
  else await gravarRascunho(e, novo);
  return novo;
}

/** Sobe a execução ou a foto da fila: o nome do cliente (só para a folha de sincronização) não vai ao servidor. */
export async function enviarExecucao(item: ItemFila) {
  const { _cliente_nome: _n, ...corpo } = item.corpo as Record<string, unknown>;
  return enviarHttp({ ...item, corpo });
}
