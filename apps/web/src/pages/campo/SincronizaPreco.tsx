// REGRAS-78: o catálogo manda o preço para 1 unidade e sem cliente. Quantidade mínima e preço combinado com o cliente dependem do
// pedido: com sinal, cada linha com preço do sistema pergunta ao mesmo resolvedor do formulário (`GET /precos/resolver`). Sem tela.
// Sem sinal fica o preço da tabela do catálogo; o preço digitado pelo vendedor nunca muda.
import { useEffect } from "react";
import { useQuery } from "@tanstack/react-query";
import { apiNum } from "../../lib/numeros";
import { useRede } from "../../lib/offline/rede";
import { api, useMe } from "../../lib/session";
import { useCarrinho, type LinhaCampo } from "./carrinho";
import { chaveDoPreco, precoDoSistema } from "./carrinho-calculo";
import { useRegrasCampo } from "./regras";

function Linha({ l, cliente, doPedido, loja }: { l: LinhaCampo; cliente: string | undefined; doPedido: string | undefined; loja: string }) {
  const { definirPrecoResolvido } = useCarrinho();
  // a tabela marcada como padrão responde como a venda sem tabela escolhida, como no catálogo
  const tabela = l.precos?.find((p) => p.tabela_id === l.tabela_id)?.padrao ? undefined : l.tabela_id;
  const chave = chaveDoPreco(l, doPedido);
  // erro-silencioso: sem resposta fica o preço do catálogo; o servidor confere o preço ao gravar o pedido
  const q = useQuery({
    queryKey: ["campo", "preco", l.item_id, chave, tabela ?? "", loja],
    staleTime: 60_000,
    retry: false,
    queryFn: () => api.call(api.client.GET("/precos/resolver", { params: { query: { item_id: l.item_id, quantidade: apiNum(l.quantidade), loja_id: loja, ...(cliente ? { cliente_id: cliente } : {}), ...(tabela ? { tabela_id: tabela } : {}) } } })),
  });
  // com erro a linha fica como está
  const resposta = q.isError ? undefined : q.data;
  const regra = resposta?.regra_id ? resposta.valor : undefined;
  useEffect(() => {
    if (resposta) definirPrecoResolvido(l.item_id, l.variacao, chave, regra);
  }, [resposta, regra, chave, l.item_id, l.variacao, definirPrecoResolvido]);
  return null;
}

export default function SincronizaPreco() {
  const { linhas, rascunho } = useCarrinho();
  const { promos } = useRegrasCampo();
  const online = useRede().online;
  const loja = useMe().data?.loja_atual.id;
  // pedido assinado ou já em envio não muda de preço sozinho
  if (!online || !loja || !promos?.regras_de_preco || !rascunho || rascunho.assinatura || rascunho.data_envio) return null;
  // o cliente cadastrado sem sinal ainda não existe no sistema
  const cliente = rascunho.cliente && !rascunho.cliente.provisorio ? rascunho.cliente.id : undefined;
  return <>{linhas.filter(precoDoSistema).map((l) => <Linha key={`${l.item_id}:${l.variacao}:${l.embalagem?.id ?? ""}`} l={l} cliente={cliente} doPedido={rascunho.cliente?.id} loja={loja} />)}</>;
}
