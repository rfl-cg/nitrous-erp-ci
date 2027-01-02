// «Vender» fora do app do vendedor (Produtos e ficha do produto): quando oferecer, o que avisar no resumo e como levar o produto
// ao pedido. As telas entregam o que sai daqui à `ResumoProdutoFolha`.
import { useNavigate } from "@tanstack/react-router";
import { msgErroLeitura } from "../../lib/erro";
import { escopoDe } from "../../lib/offline/armazem";
import { session, useCan, useMe } from "../../lib/session";
import { PERM_CAMPO } from "../../shell/modo-campo";
import { useToast } from "../../ui/ui";
import { AVISO_FORA_DO_CATALOGO, useAbrirAlternativa } from "./alternativas-campo";
import { useCarrinho } from "./carrinho";

export function useVender() {
  const can = useCan();
  const me = useMe().data;
  const nav = useNavigate();
  const toast = useToast();
  const carrinho = useCarrinho();
  const achar = useAbrirAlternativa(me ? escopoDe(me) : undefined);
  // no acesso de suporte o app do vendedor não abre: o botão não teria efeito
  if (!can(PERM_CAMPO) || session.suporte) return {};
  const emAndamento = carrinho.carregado && (carrinho.linhas.length > 0 || !!carrinho.cliente);
  return {
    avisoVender: !emAndamento ? undefined : carrinho.cliente ? `O item entra no pedido em andamento de ${carrinho.cliente.nome}.` : "O item entra no pedido em andamento, ainda sem cliente.",
    // o pedido começa no catálogo, que abre este produto (ou a variação escolhida) para receber a quantidade
    aoVender: async (produtoId: string, variacaoId: string | undefined, nome: string) => {
      const alvo = variacaoId ?? produtoId;
      try {
        // quem não vê o produto no catálogo é avisado aqui, sem sair da tela
        if (!(await achar(alvo, nome))) return void toast(AVISO_FORA_DO_CATALOGO, "erro");
      } catch (e) {
        return void toast(msgErroLeitura(e, "Não foi possível abrir o produto."), "erro");
      }
      void nav({ to: "/campo", search: { vender: alvo, busca: nome } as never });
    },
  };
}
