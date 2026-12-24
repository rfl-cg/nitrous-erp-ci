// O check-in da visita e o salto para o pedido, iguais em «Minha rota» e em «Hoje» (VU-02).
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import type { Escopo } from "../../lib/offline/armazem";
import { useConfirm } from "../../ui/ui";
import { useCarrinho } from "./carrinho";
import { CheckinSheet, type AlvoCheckin } from "./Checkin";
import type { ConfigRotas } from "./rota-local";

export function useCheckinDaRota(escopo: Escopo | undefined, config: ConfigRotas | undefined) {
  const nav = useNavigate();
  const carrinho = useCarrinho();
  const { confirm, node } = useConfirm();
  const [alvo, setAlvo] = useState<AlvoCheckin | null>(null);

  /** Abre o pedido (ou a sugestão) do cliente; se há um pedido de outro aberto, pergunta antes de trocar. */
  const pedidoPara = async (a: { cliente_id: string; nome: string }, destino: "/campo/pedido" | "/campo/sugestao" = "/campo/pedido") => {
    const c = carrinho.cliente;
    if (carrinho.itens > 0 && c && c.id !== a.cliente_id && !(await confirm("Trocar o cliente do pedido em andamento?", `Há um pedido de ${c.nome} aberto, com ${carrinho.itens} ${carrinho.itens === 1 ? "item" : "itens"}. Ele passa a ser de ${a.nome}.`, "Trocar o cliente"))) {
      void nav({ to: "/campo/pedido" });
      return;
    }
    carrinho.definirCliente({ id: a.cliente_id, nome: a.nome });
    void nav({ to: destino });
  };

  return {
    abrirCheckin: setAlvo,
    pedidoPara,
    folhas: (
      <>
        <CheckinSheet alvo={alvo} config={config} escopo={escopo} onFechar={() => setAlvo(null)} onPedido={(a) => void pedidoPara(a)} />
        {node}
      </>
    ),
  };
}
