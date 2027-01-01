// «Novo orçamento» e «Nova venda» no celular (CEL-05): o mesmo fluxo do app de campo (catálogo, cliente, pagamento, revisão).
// O formulário completo segue a um toque, em «Ver formulário completo» (ou com `?completo=1`).
import { useNavigate } from "@tanstack/react-router";
import { useEffect, useRef } from "react";
import { Spinner, useToast } from "../../ui/ui";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { useCarrinho } from "../campo/carrinho";
import { guardarPedidoDeOutroCliente } from "../campo/repetir";
import type { Etapa } from "./comum";

export default function NovoNoCelular({ etapa }: { etapa: Etapa }) {
  const c = useCarrinho();
  const nav = useNavigate();
  const toast = useToast();
  const avisar = useAvisarFalha();
  const feito = useRef(false);
  useEffect(() => {
    if (!c.carregado || feito.current) return;
    feito.current = true;
    void avisar(async () => {
      // `?cliente=` (ficha do cliente, devolução): o fluxo começa com ele
      const busca = new URLSearchParams(window.location.search);
      const id = busca.get("cliente");
      if (id && c.cliente?.id !== id) {
        const guardado_de = await guardarPedidoDeOutroCliente(c, id);
        if (guardado_de) toast(`O pedido de ${guardado_de} foi salvo em Rascunhos.`);
        c.definirCliente({ id, nome: busca.get("clienteNome") || "Cliente" });
      }
      c.definirDocumento(etapa === "venda" ? "venda" : undefined);
      await nav({ to: "/campo", replace: true });
    }, "Não foi possível iniciar o pedido neste aparelho.")();
    // eslint-disable-next-line react-hooks/exhaustive-deps -- uma vez, quando o pedido guardado termina de carregar
  }, [c.carregado]);
  return <div className="page"><Spinner /></div>;
}
