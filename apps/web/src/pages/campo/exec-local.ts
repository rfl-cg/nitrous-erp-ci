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
import { enviarHttp, filaCampo, type Envio, type ItemFila } from "../../lib/offline/fila";

export type Campanha = Schemas["CampanhaExec"];
export type ItemExec = Schemas["ItemExec"];
export type ExecucaoCorpo = Schemas["ExecucaoInput"];
type RespostaVista = Schemas["RespostaVista"];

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
 * O check-in foi descartado: a execução dele ainda guardada no aparelho continua, sem a ligação com a visita, que não vai existir no sistema
 * (o servidor recusaria a execução para sempre). A que já está na fila é solta junto do descarte (`descarteDoCheckin`).
 */
export async function soltarVisitaDosRascunhos(e: Escopo, visitaId: string): Promise<void> {
  await naVez(async () => {
    for (const r of await colecao<RascunhoExec>("meta", e).listar()) if (r?.visita_id === visitaId && r.campanha_id) exigirGravado(await rasc(e, r.cliente_id, r.campanha_id).gravar({ ...r, visita_id: undefined }), "a execução");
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
  const corpo = corpoExecucao(c, r, status);
  // com o texto da pergunta: se o sistema recusar, o vendedor lê o que respondeu mesmo que a campanha já tenha saído da rota
  const _vista: RespostaVista[] = (corpo.respostas ?? []).map((x) => {
    const i = c.itens.find((y) => y.id === x.item_id)!;
    return { item_id: x.item_id, texto: i.texto, tipo: i.tipo, presenca: x.presenca ?? "", valor_num: x.valor_num ?? null, valor_texto: x.valor_texto ?? "" };
  });
  await f.enfileirar({ tipo: "execucao", metodo: "POST", caminho: "/campo/execucoes", corpo: { ...corpo, _cliente_nome, _campanha: c.nome, _vista }, idempotency_key: novoId() });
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

// ---------- A execução que o sistema não aceita mais (CAMPO-04) ----------

/** O código com que a API diz que esta execução não muda mais: reenviar nunca daria certo. */
const NAO_MUDA = "execucao-nao-muda";

export type FotoRetida = { id: string; dataUrl: string };
/** O que o item recusado em definitivo guarda: as fotos da tentativa, que não sobem. */
type RecusaDefinitiva = { definitiva: true; fotos: FotoRetida[] };

export const recusaDefinitiva = (i: ItemFila) => (i.tipo === "execucao" && i.estado === "revisao" && (i.dados as RecusaDefinitiva | undefined)?.definitiva ? (i.dados as RecusaDefinitiva) : undefined);

type CorpoFoto = { foto: string };
/** A foto desta tentativa: da mesma execução e posta na fila depois dela (a de um «Salvar rascunho» anterior vem antes e é legítima). */
const daTentativa = (exec: ItemFila, foto: ItemFila) =>
  foto.tipo === "execucao-foto" && foto.seq > exec.seq && foto.caminho.startsWith(`/campo/execucoes/${(exec.corpo as ExecucaoCorpo).id}/fotos/`);
const retida = (foto: ItemFila): FotoRetida => ({ id: foto.id, dataUrl: (foto.corpo as CorpoFoto).foto });

/** As fotos da tentativa recusada: as já retidas no item e as que ainda estão na fila. */
export const fotosDaTentativa = (fila: ItemFila[], exec: ItemFila): FotoRetida[] => [...(recusaDefinitiva(exec)?.fotos ?? []), ...fila.filter((i) => daTentativa(exec, i)).map(retida)];

/** «Descartar» a execução recusada em definitivo: sai a tentativa inteira, senão a foto que sobrasse iria para a execução já concluída. */
export async function descartarTentativa(e: Escopo, exec: ItemFila): Promise<void> {
  exigirGravado(await filaCampo(e).transformar((itens) => ({ apaga: [exec.id, ...itens.filter((i) => daTentativa(exec, i)).map((i) => i.id)] })), "o envio");
}

/**
 * A foto de uma tentativa recusada em definitivo não sobe: passa para o item da execução, numa gravação só, e a tela a mostra ali.
 * `undefined`: a foto não é de tentativa recusada e segue o caminho normal.
 */
async function reterFoto(e: Escopo, foto: ItemFila): Promise<Envio | undefined> {
  let daRecusada = false;
  const gravou = await filaCampo(e).transformar((itens) => {
    const exec = itens.find((i) => recusaDefinitiva(i) && daTentativa(i, foto));
    if (!exec || !itens.some((i) => i.id === foto.id)) return {};
    daRecusada = true;
    const d = recusaDefinitiva(exec)!;
    return { grava: [{ ...exec, dados: { ...d, fotos: [...d.fotos, retida(foto)] } }], apaga: [foto.id] };
  });
  if (!daRecusada) return undefined;
  return gravou ? { ok: true, largado: true } : { ok: false, espera: true };
}

/** Sobe a execução ou a foto da fila: o que é só para a tela (nome do cliente, campanha, textos das perguntas) não vai ao servidor. */
export async function enviarExecucao(e: Escopo, item: ItemFila): Promise<Envio> {
  if (item.tipo === "execucao-foto") {
    const fim = await reterFoto(e, item);
    if (fim) return fim;
  }
  const { _cliente_nome: _n, _campanha: _c, _vista: _v, ...corpo } = item.corpo as Record<string, unknown>;
  const envio = await enviarHttp({ ...item, corpo });
  return !envio.ok && "codigo" in envio && envio.codigo === NAO_MUDA ? { ...envio, dados: { definitiva: true, fotos: [] } satisfies RecusaDefinitiva } : envio;
}
