// As regras puras da fila do Modo vendedor sem sinal (VC-08): o resumo do que espera, o texto do preço que mudou e o cadastro de cliente feito sem sinal. Sem React, sem IndexedDB e sem `session`,
// para carregar no Node (teste de unidade, TEST-94). Saíram de `fila-campo.ts` sem mudar nada; `fila-campo.ts` as reexporta, então nenhum import de fora mudou.
import type { Schemas } from "@nitrous/api-client";
import { brl, digits, docAlfa, formatDoc } from "../../lib/format";
import { enderecoPrincipal, telefoneDe } from "../../lib/pessoa";
import type { ItemFila } from "../../lib/offline/fila";
import type { MudancaPreco } from "./carrinho";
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

export const textoMudanca = (m: MudancaPreco) => `${m.nome}: preço mudou de ${brl(m.de)} para ${brl(m.para)}.`;
