// As regras puras da fila do Modo vendedor sem sinal (VC-08): o resumo do que espera, o texto do preço que mudou e o cadastro de cliente feito sem sinal. Sem React, sem IndexedDB e sem `session`,
// para carregar no Node (teste de unidade, TEST-94). Saíram de `fila-campo.ts` sem mudar nada; `fila-campo.ts` as reexporta, então nenhum import de fora mudou.
import type { Schemas } from "@nitrous/api-client";
import { brl, digits, docAlfa, formatDoc } from "../../lib/format";
import { enderecoPrincipal, telefoneDe } from "../../lib/pessoa";
import type { ItemFila } from "../../lib/offline/fila";
import { assinaturaNoCliente } from "./assinatura-regras";
import type { MudancaPreco, RascunhoCampo } from "./carrinho";
import type { ClienteCampo } from "./cliente";

type PessoaInput = Schemas["PessoaInput"];

/** O documento como vai para o servidor (espelha `documentoDoCadastro` de `cadastros/pessoas.go`): o de estrangeiro como foi digitado, o CPF
 *  só com os números e o CNPJ sem pontuação, mantendo as letras do alfanumérico (ROB-132). */
const documentoDoCadastro = ({ tipo_pessoa, documento }: PessoaInput) => (tipo_pessoa === "EX" ? (documento ?? "") : tipo_pessoa === "PF" ? digits(documento) : docAlfa(documento));

/** O cadastro como o item «cliente» da fila o guarda e envia. */
export const inputDaFila = (input: PessoaInput): PessoaInput => ({ ...input, documento: documentoDoCadastro(input) || undefined });

/** O cliente provisório (id `tmp-…`) que a tela mostra enquanto o cadastro espera na fila. */
export function deInput(id: string, input: PessoaInput): ClienteCampo {
  const doc = documentoDoCadastro(input);
  const end = enderecoPrincipal(input.enderecos);
  return {
    id,
    nome: input.nome,
    razaoSocial: input.razao_social || undefined,
    documento: doc || undefined,
    documentoFormatado: input.tipo_pessoa === "EX" ? doc || undefined : formatDoc(doc) || undefined,
    cidade: end?.cidade || undefined,
    uf: end?.uf || undefined,
    telefone: telefoneDe(input) || undefined,
    provisorio: true,
  };
}

/** O que a fila tem para o vendedor ver: pedidos esperando e cadastros que precisam de decisão ou de revisão. */
export const resumoFila = (itens: ItemFila[]) => ({
  pedidos: itens.filter((i) => i.tipo === "pedido").length,
  clientes: itens.filter((i) => i.tipo === "cliente").length,
  visitas: itens.filter((i) => i.tipo === "visita").length,
  decisoes: itens.filter((i) => i.tipo === "cliente" && i.estado === "revisao").length,
  contagens: itens.filter((i) => i.tipo === "contagem").length,
  total: itens.length,
});

/**
 * O check-in da mesma visita que ainda está na fila (esperando ou recusado). Enquanto ele estiver, o check-out espera: enviado antes,
 * o servidor responde 404 e o check-out ficava preso em «precisa de revisão» mesmo depois de o check-in subir.
 */
export const checkinNaFila = (itens: ItemFila[], checkout: ItemFila) =>
  itens.find((i) => i.tipo === "visita" && (i.corpo as { id?: string }).id === (checkout.corpo as { visita_id: string }).visita_id);

export const textoMudanca = (m: MudancaPreco) => `${m.nome}: preço alterado de ${brl(m.de)} para ${brl(m.para)}.`;

// ---------- Descartar o que o sistema recusou (cliente novo e check-in) ----------

/**
 * O pedido em andamento ou guardado sem o cliente cujo cadastro foi descartado. Nada dele se perde: só o cliente sai (a foto da fachada,
 * que é dele, sai junto; a assinatura passa a pedir refazer).
 */
export const semOCliente = <R extends RascunhoCampo>(r: R): R => ({ ...r, cliente: undefined, assinatura: assinaturaNoCliente(r.assinatura, r.cliente?.id, undefined) });

/**
 * O pedido guardado que esperava o cadastro descartado: vai para «Para conferir» sem cliente, com o motivo. O relógio da validade recomeça,
 * porque sem cliente a assinatura deixa de valer e um rascunho antigo sumiria na abertura seguinte da lista.
 */
export const paraConferirSemCliente = (r: RascunhoCampo, agora: string): RascunhoCampo => ({
  ...semOCliente(r),
  estado: "precisa_revisao",
  mexido_em: agora,
  erros: [`O cadastro do cliente novo «${r.cliente?.nome ?? ""}» foi descartado. Selecione o cliente deste pedido.`, ...(r.mudancas?.map(textoMudanca) ?? [])],
});

/** A pergunta antes de descartar o cadastro: diz o que acontece com cada pedido que esperava por ele. */
export function textoDescartarCliente(nome: string, d: { guardados: number; emAndamento: boolean }) {
  const pedidos =
    d.guardados === 1
      ? " O pedido salvo para este cliente NÃO é excluído: sai da fila e vai para «Pendente de conferência», sem cliente, até a seleção de outro."
      : d.guardados > 1
        ? ` Os ${d.guardados} pedidos salvos para este cliente NÃO são excluídos: saem da fila e vão para «Pendente de conferência», sem cliente, até a seleção de outro.`
        : "";
  const aberto = d.emAndamento ? " O pedido em andamento fica sem cliente, com os itens." : "";
  return `O cadastro de «${nome}» será excluído deste aparelho e não será enviado ao sistema.${pedidos || aberto ? pedidos + aberto : " Nenhum pedido neste aparelho depende dele."}`;
}

/** A pergunta antes de descartar o check-in: diz o que mais sai (ou fica) com ele. */
export function textoDescartarCheckin(nome: string, d: { checkout: boolean; fala: boolean; execucao: boolean }) {
  return [
    `O check-in de «${nome}» será excluído deste aparelho e não será enviado ao sistema: a visita não é registrada.`,
    d.checkout ? "O check-out desta visita está na fila e também é excluído, pois não é enviado sem o check-in." : "",
    d.fala ? "A fala salva desta visita também é excluída." : "",
    d.execucao ? "A execução no ponto de venda é mantida, sem vínculo com a visita." : "",
  ].filter(Boolean).join(" ");
}

/**
 * O que «Descartar» o check-in muda na fila, numa vez só: o check-out e a fala da mesma visita saem com ele; a execução no ponto de venda
 * continua, sem a ligação com a visita (chave nova, porque o corpo mudou).
 */
export function descarteDoCheckin(itens: ItemFila[], checkin: ItemFila, novaChave: () => string): { grava: ItemFila[]; apaga: string[] } {
  const { id } = checkin.corpo as { id: string };
  const da = (i: ItemFila) => (i.corpo as { visita_id?: string }).visita_id === id;
  return {
    apaga: [checkin.id, ...itens.filter((i) => (i.tipo === "checkout" || i.tipo === "visita_ditada") && da(i)).map((i) => i.id)],
    grava: itens.filter((i) => i.tipo === "execucao" && da(i)).map((i) => ({ ...i, corpo: { ...(i.corpo as object), visita_id: undefined }, idempotency_key: novaChave(), estado: "pendente", erro: undefined, dados: undefined, proxima_em: 0 })),
  };
}
