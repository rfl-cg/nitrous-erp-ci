// A ficha do cliente, o check-in da visita e o salto para o pedido, iguais em «Minha rota» e em «Hoje» (VU-02).
import { useNavigate } from "@tanstack/react-router";
import { useState } from "react";
import { hojeISO } from "../../lib/datas";
import type { Escopo } from "../../lib/offline/armazem";
import { useConfirm } from "../../ui/ui";
import { useCarrinho } from "./carrinho";
import { CheckinSheet, type AlvoCheckin } from "./Checkin";
import { Cliente360Sheet } from "./Cliente360";
import { OportunidadeFormSheet } from "./OportSheets";
import type { DiaVisto, ParadaVista, useRotaCampo } from "./rota-local";

export type Ficha = { cliente_id: string; nome: string; parada: ParadaVista | null };

export const alvoDaParada = (p: ParadaVista, d: DiaVisto): AlvoCheckin => ({ cliente_id: p.cliente_id, nome: p.nome, rota_id: d.rota_id, parada: p });

export function useCheckinDaRota(escopo: Escopo | undefined, rota: ReturnType<typeof useRotaCampo>["rota"], dias: DiaVisto[]) {
  const nav = useNavigate();
  const carrinho = useCarrinho();
  const { confirm, node } = useConfirm();
  const [alvo, setAlvo] = useState<AlvoCheckin | null>(null);
  const [ver, setVer] = useState<Ficha | null>(null);
  const [novaOp, setNovaOp] = useState<{ id: string; nome: string } | null>(null);

  /** Abre o pedido (ou a sugestão) do cliente; se há um pedido de outro aberto, pergunta antes de trocar. */
  const pedidoPara = async (a: { cliente_id: string; nome: string }, destino: "/campo/pedido" | "/campo/sugestao" = "/campo/pedido") => {
    const c = carrinho.cliente;
    if (carrinho.itens > 0 && c && c.id !== a.cliente_id && !(await confirm("Alterar o cliente do pedido em andamento?", `Há um pedido de ${c.nome} aberto, com ${carrinho.itens} ${carrinho.itens === 1 ? "item" : "itens"}. Ele passará para ${a.nome}.`, "Alterar o cliente", false, "Cancelar", true))) {
      void nav({ to: "/campo/pedido" });
      return;
    }
    carrinho.definirCliente({ id: a.cliente_id, nome: a.nome });
    void nav({ to: destino });
  };

  // «Fazer check-in» na ficha: só para a parada de hoje ainda sem visita
  const parada = ver?.parada && !ver.parada.visita_id ? ver.parada : null;
  const diaDaFicha = parada ? dias.find((d) => d.data === hojeISO() && d.paradas.some((p) => p.id === parada.id)) : undefined;

  return {
    abrirCheckin: setAlvo,
    abrirFicha: setVer,
    pedidoPara,
    folhas: (
      <>
        <CheckinSheet alvo={alvo} config={rota?.config} escopo={escopo} onFechar={() => setAlvo(null)} onPedido={(a) => void pedidoPara(a)} />
        <Cliente360Sheet
          clienteId={ver?.cliente_id ?? null}
          nome={ver?.nome}
          baixados={rota?.clientes_360}
          onFechar={() => setVer(null)}
          onExecucao={ver ? () => { const a = ver; setVer(null); void nav({ to: "/campo/execucao/$clienteId", params: { clienteId: a.cliente_id }, search: { visita: a.parada?.visita_id ?? undefined, nome: a.nome } as never }); } : undefined}
          onOportunidade={ver ? () => { setNovaOp({ id: ver.cliente_id, nome: ver.nome }); setVer(null); } : undefined}
          onSugestao={ver ? () => { const a = ver; setVer(null); void pedidoPara({ cliente_id: a.cliente_id, nome: a.nome }, "/campo/sugestao"); } : undefined}
          onCheckin={parada && diaDaFicha ? () => { setAlvo(alvoDaParada(parada, diaDaFicha)); setVer(null); } : undefined}
        />
        <OportunidadeFormSheet aberto={!!novaOp} cliente={novaOp} onFechar={() => setNovaOp(null)} />
        {node}
      </>
    ),
  };
}
