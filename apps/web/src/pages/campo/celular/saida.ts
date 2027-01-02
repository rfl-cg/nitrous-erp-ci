// CEL-05: a saída do catálogo quando o pedido tomou o lugar da barra de baixo. Volta à tela de onde a pessoa entrou no pedido
// (catálogo, cliente, pagamento e revisão contam como o mesmo fluxo). Sem tela anterior, quem é vendedor vai para «Hoje» ou
// «Pedidos» do Modo vendedor (o Início o devolveria ao catálogo na primeira vez: `entradaCampo`); os demais, para o Início.
import { useNavigate, useRouter, useRouterState } from "@tanstack/react-router";
import { useRef } from "react";
import { can, type Me } from "../../../lib/session";
import { ehVendedor } from "../../../shell/modo-campo";
import { useToast } from "../../../ui/ui";

const DO_FLUXO = /^\/campo(\/pedido|\/revisar)?\/?$/;

/** `guarda`: o aparelho está salvando o pedido; quando não está, o aviso «salvo» não aparece (a faixa já diz). */
export function useSaidaDoFluxo(me: Me | undefined, guarda: boolean) {
  const router = useRouter();
  const nav = useNavigate();
  const toast = useToast();
  const { pathname, indice } = useRouterState({ select: (s) => ({ pathname: s.location.pathname, indice: s.location.state.__TSR_index }), structuralSharing: true });
  // a posição no histórico em que o fluxo começou
  const entrada = useRef<number | null>(null);
  if (!DO_FLUXO.test(pathname)) entrada.current = null;
  else if (entrada.current === null || indice < entrada.current) entrada.current = indice;
  return () => {
    if (guarda) toast("Pedido salvo neste aparelho.");
    const passos = (entrada.current ?? 0) - 1 - indice;
    if ((entrada.current ?? 0) > 0) router.history.go(passos);
    else if (!me?.so_campo && !ehVendedor(me)) void nav({ to: "/" });
    else void nav({ to: can(me, "rotas.visitar") || can(me, "agenda.ver") ? "/campo/hoje" : "/campo/rascunhos" });
  };
}
