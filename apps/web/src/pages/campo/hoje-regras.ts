// «Hoje» do Modo vendedor (AG-11): as contas puras do dia do vendedor. Sem React, sem `session` e sem IndexedDB, para carregar no Node
// (teste de unidade `campo-hoje.test.mjs`). Lê só o que já existe: as paradas da rota (`rota-local`), as tarefas e retornos em aberto da
// Agenda e as oportunidades com a próxima ação vencida (CRM de campo). Não cria dado nem regra nova de servidor.
import type { Schemas } from "@nitrous/api-client";
import type { ItemFila } from "../../lib/offline/fila";
import type { ParadaVista } from "./rota-calculo";

export type ItemAgenda = Schemas["AgendaItem"];
export type OportCampo = Schemas["Oportunidade"];

/** Uma tarefa ou retorno concluído que espera na fila (`POST /agenda/itens/{id}/concluir`): o id vem do caminho do item e a ocorrência, do corpo. */
export type CorpoConclusaoFila = { id: string; ocorrencia?: string };
export const TIPO_FILA_CONCLUSAO = "agenda";

/** A chave de um item da agenda: o id e, na série repetida, o dia da ocorrência. */
export const chaveAgenda = (it: Pick<ItemAgenda, "id" | "ocorrencia">) => `${it.id}|${it.ocorrencia || ""}`;

/** As conclusões que ainda esperam na fila deste aparelho (as recusadas pelo servidor voltam para a lista e ficam na folha de sincronia). */
export const caminhoConclusao = (id: string) => `/agenda/itens/${id}/concluir`;
export const conclusoesDaFila = (itens: ItemFila[]): CorpoConclusaoFila[] =>
  itens
    .filter((i) => i.tipo === TIPO_FILA_CONCLUSAO && i.estado !== "revisao")
    .map((i) => ({ id: i.caminho.split("/")[3] ?? "", ocorrencia: (i.corpo as { ocorrencia?: string } | undefined)?.ocorrencia }));

/**
 * O «Fechamento do dia» sobre a fila deste aparelho: o que ainda aguarda conexão, por assunto, e o que o sistema recusou (não
 * aguarda nada: precisa de decisão). A visita conta uma vez, tenha o check-in, o check-out ou os dois na fila.
 */
export function fechoDaFila(itens: ItemFila[]) {
  const esperando = itens.filter((i) => i.estado !== "revisao");
  const doTipo = (...tipos: string[]) => esperando.filter((i) => tipos.includes(i.tipo));
  const visitas = new Set(doTipo("visita", "checkout").map((i) => (i.tipo === "visita" ? (i.corpo as { id: string }).id : (i.corpo as { visita_id: string }).visita_id)));
  return {
    pedidos: doTipo("pedido").length,
    visitas: visitas.size,
    conclusoes: conclusoesDaFila(itens).length,
    outros: esperando.length - doTipo("pedido", "visita", "checkout", TIPO_FILA_CONCLUSAO).length,
    recusados: itens.length - esperando.length,
  };
}

/** Dias entre dois dias `AAAA-MM-DD` (positivo: `a` é depois de `b`). */
export function diasEntre(a: string, b: string): number {
  return Math.round((Date.parse(`${a.slice(0, 10)}T12:00:00Z`) - Date.parse(`${b.slice(0, 10)}T12:00:00Z`)) / 86_400_000);
}

/** «hoje», «venceu ontem», «venceu há 3 dias»: o prazo de um item em aberto. Itens futuros não entram no «Hoje». */
export const textoPrazo = (dia: string, hoje: string): string => {
  const d = diasEntre(hoje, dia);
  return d <= 0 ? "hoje" : d === 1 ? "venceu ontem" : `venceu há ${d} dias`;
};

export type ItemDia = { chave: string; origem: "agenda" | "oportunidade"; item?: ItemAgenda; oport?: OportCampo; dia: string; atraso: number };

/** Tarefas ou retornos em aberto da Agenda até hoje, sem os que o vendedor já concluiu neste aparelho; mais atrasado primeiro, depois pela hora. */
export function abertosDaAgenda(itens: ItemAgenda[], tipo: "tarefa" | "retorno", hoje: string, naFila: CorpoConclusaoFila[]): ItemDia[] {
  const feitas = new Set(naFila.map((c) => `${c.id}|${c.ocorrencia || ""}`));
  return itens
    .filter((i) => i.camada === "meus" && i.tipo === tipo && !i.concluido && i.dia <= hoje && !feitas.has(chaveAgenda(i)))
    .map((i): ItemDia => ({ chave: chaveAgenda(i), origem: "agenda", item: i, dia: i.dia, atraso: Math.max(0, diasEntre(hoje, i.dia)) }))
    .sort((a, b) => a.dia.localeCompare(b.dia) || +new Date(a.item!.inicio) - +new Date(b.item!.inicio) || a.item!.titulo.localeCompare(b.item!.titulo, "pt-BR"));
}

/** Retorno do CRM de campo: a oportunidade aberta cuja próxima ação é hoje ou já venceu. */
export function oportunidadesDevidas(ops: OportCampo[], hoje: string): ItemDia[] {
  return ops
    .filter((o) => o.etapa_tipo === "aberta" && !!o.proxima_acao_em && o.proxima_acao_em.slice(0, 10) <= hoje)
    .map((o): ItemDia => ({ chave: `op:${o.id}`, origem: "oportunidade", oport: o, dia: o.proxima_acao_em!.slice(0, 10), atraso: Math.max(0, diasEntre(hoje, o.proxima_acao_em!)) }))
    .sort((a, b) => a.dia.localeCompare(b.dia) || a.oport!.titulo.localeCompare(b.oport!.titulo, "pt-BR"));
}

/** Retornos do dia: os da Agenda e as oportunidades com a próxima ação vencida, juntos, do mais atrasado ao mais recente. */
export const retornosDoDia = (agenda: ItemDia[], oport: ItemDia[]): ItemDia[] => [...agenda, ...oport].sort((a, b) => a.dia.localeCompare(b.dia) || (a.origem === b.origem ? 0 : a.origem === "agenda" ? -1 : 1));

/** A parada já foi visitada (check-in feito e a visita não está mais em andamento). */
export const paradaFeita = (p: Pick<ParadaVista, "visita_id" | "em_andamento">) => !!p.visita_id && !p.em_andamento;

/** A próxima parada da rota: a primeira que falta, na ordem, fora a do cliente em que o vendedor está («Visita concluída» e «Pedido enviado»). */
export const proximaParada = <P extends Pick<ParadaVista, "visita_id" | "em_andamento"> & { cliente_id?: string }>(paradas: P[], clienteAtual?: string): P | undefined =>
  paradas.find((p) => (!clienteAtual || p.cliente_id !== clienteAtual) && !paradaFeita(p));

export type ResumoHoje = {
  visitasFeitas: number;
  visitasTotal: number;
  proxima: string | null;
  retornos: number;
  tarefas: number;
  atrasados: number;
};

/** Pedidos ainda em aberto neste aparelho (exclui os já enviados e os que estão na fila aguardando conexão). */
export const rascunhosAbertos = <R extends { estado: string }>(rascunhos: readonly R[]) =>
  rascunhos.filter((r) => r.estado === "rascunho" || r.estado === "pronto" || r.estado === "precisa_revisao");

/** Os números do alto da tela: visitas feitas, retornos e tarefas em aberto e quantos já passaram do prazo. */
export function resumirDia(paradas: Pick<ParadaVista, "visita_id" | "em_andamento" | "nome">[], retornos: ItemDia[], tarefas: ItemDia[]): ResumoHoje {
  return {
    visitasFeitas: paradas.filter(paradaFeita).length,
    visitasTotal: paradas.length,
    proxima: proximaParada(paradas)?.nome ?? null,
    retornos: retornos.length,
    tarefas: tarefas.length,
    atrasados: [...retornos, ...tarefas].filter((i) => i.atraso > 0).length,
  };
}
