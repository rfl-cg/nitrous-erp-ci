// REGRAS-78: o catálogo manda o preço para 1 unidade e sem cliente. Quantidade mínima e preço combinado com o cliente dependem do
// pedido: com sinal, cada linha com preço do sistema pergunta ao mesmo resolvedor do formulário (`GET /precos/resolver`). Sem tela.
// Sem sinal fica o preço da tabela do catálogo; o preço digitado pelo vendedor nunca muda.
import { useEffect } from "react";
import { useQuery } from "@tanstack/react-query";
import { useRede } from "../../lib/offline/rede";
import { useMe } from "../../lib/session";
import { useToast } from "../../ui/ui";
import { useCarrinho, type LinhaCampo } from "./carrinho";
import { chaveDoPreco, mudancaDePreco, precoDoSistema } from "./carrinho-calculo";
import { textoMudanca } from "./fila-campo-regras";
import { clienteDoSistema, perguntarPreco } from "./precos-mudaram";
import { useRegrasCampo } from "./regras";

function Linha({ l, cliente, doPedido, loja }: { l: LinhaCampo; cliente: string | undefined; doPedido: string | undefined; loja: string }) {
  const { definirPrecoResolvido } = useCarrinho();
  const toast = useToast();
  const chave = chaveDoPreco(l, doPedido);
  // erro-silencioso: sem resposta fica o preço do catálogo; o envio confere o preço de novo
  const q = useQuery({
    queryKey: ["campo", "preco", l.item_id, chave, l.tabela_id, loja],
    staleTime: 60_000,
    retry: false,
    queryFn: () => perguntarPreco(l, cliente, loja),
  });
  // com erro a linha fica como está
  const resposta = q.isError ? undefined : q.data;
  // o preço de hoje, com ou sem regra: a promoção encerrada também muda a linha que a guardou
  const hoje = resposta?.encontrado ? resposta.valor : undefined;
  useEffect(() => {
    if (hoje === undefined) return;
    const mudanca = mudancaDePreco(l, hoje);
    definirPrecoResolvido(l.item_id, l.variacao, chave, hoje);
    if (mudanca) toast(textoMudanca(mudanca));
    // eslint-disable-next-line react-hooks/exhaustive-deps -- só uma resposta nova muda a linha; `l` é o estado que ela altera
  }, [hoje, chave, l.item_id, l.variacao, definirPrecoResolvido]);
  return null;
}

export default function SincronizaPreco() {
  const { linhas, rascunho } = useCarrinho();
  const { promos } = useRegrasCampo();
  const online = useRede().online;
  const loja = useMe().data?.loja_atual.id;
  // pedido assinado ou já em envio não muda de preço sozinho
  if (!online || !loja || !promos?.regras_de_preco || !rascunho || rascunho.assinatura || rascunho.data_envio) return null;
  const cliente = clienteDoSistema(rascunho);
  return <>{linhas.filter(precoDoSistema).map((l) => <Linha key={`${l.item_id}:${l.variacao}:${l.embalagem?.id ?? ""}`} l={l} cliente={cliente} doPedido={rascunho.cliente?.id} loja={loja} />)}</>;
}
