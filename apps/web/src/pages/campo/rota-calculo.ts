// Contas puras da rota do Modo vendedor (TEST-91): a distância até o cliente, a avaliação do check-in (raio e precisão do GPS), a rota com o que ainda
// está na fila do aparelho e os links de mapa e telefone. Sem React, sem `session` e sem IndexedDB, para carregar no Node (teste de unidade).
// Saíram de `rota-local.ts` sem mudar nada; `rota-local.ts` as reexporta, então nenhum import de fora mudou.
import type { Schemas } from "@nitrous/api-client";
import { diaISO } from "../../lib/datas.ts";
import { ehIOS } from "../../lib/ios.ts";

export type DiaCampo = Schemas["DiaCampo"];
export type ParadaRota = Schemas["ParadaRotaVisita"];
export type VisitaInput = Schemas["VisitaInput"];
export type ConfigRotas = Schemas["ConfigRotasVisita"];
export type CheckoutInput = Schemas["CheckoutInput"];

export type Posicao = { lat: number; lng: number; precisao_m: number };

/** Distância em metros, em linha reta. */
export function distanciaM(a: { lat: number; lng: number }, b: { lat: number; lng: number }): number {
  const rad = Math.PI / 180;
  const dLat = (b.lat - a.lat) * rad;
  const dLng = (b.lng - a.lng) * rad;
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(a.lat * rad) * Math.cos(b.lat * rad) * Math.sin(dLng / 2) ** 2;
  return 2 * 6371000 * Math.asin(Math.min(1, Math.sqrt(h)));
}

export type Avaliacao = { status: "normal" | "contestada"; motivo: "" | "fora_do_raio" | "gps_impreciso" | "sem_gps" | "sem_ancora"; distancia_m: number | null; raio_m: number };

/** A mesma regra do servidor, para a tela dizer «você está a 35 m» antes de enviar (o servidor decide de verdade ao receber). */
export function avaliar(pos: Posicao | null, parada: Pick<ParadaRota, "lat" | "lng" | "raio_m"> | null, cfg: Pick<ConfigRotas, "raio_padrao_m" | "precisao_max_m">): Avaliacao {
  const raio = parada?.raio_m ?? cfg.raio_padrao_m;
  if (!pos) return { status: "contestada", motivo: "sem_gps", distancia_m: null, raio_m: raio };
  if (!parada || parada.lat == null || parada.lng == null) return { status: "contestada", motivo: "sem_ancora", distancia_m: null, raio_m: raio };
  const d = Math.round(distanciaM(pos, { lat: parada.lat, lng: parada.lng }));
  // precisão ausente (ou que não é número) também é impreciso, como no servidor (rotas/visitas.go:211: `PrecisaoM == nil || … > max`)
  const precisao: unknown = pos.precisao_m;
  if (typeof precisao !== "number" || !(precisao <= cfg.precisao_max_m)) return { status: "contestada", motivo: "gps_impreciso", distancia_m: d, raio_m: raio };
  if (d > raio) return { status: "contestada", motivo: "fora_do_raio", distancia_m: d, raio_m: raio };
  return { status: "normal", motivo: "", distancia_m: d, raio_m: raio };
}

/** Parada como a tela a mostra: o servidor mais o que ainda está só neste aparelho (check-in na fila). */
export type ParadaVista = ParadaRota & { naFila?: boolean; checkoutNaFila?: boolean };
export type DiaVisto = Omit<DiaCampo, "paradas"> & { paradas: ParadaVista[]; avulsas: VisitaPendente[] };
export type VisitaPendente = { id: string; cliente_id: string; cliente_nome: string; checkin_em: string; resultado: string; status: string; motivo: string };

export type CorpoVisitaFila = VisitaInput & { cliente_nome?: string; avaliacao?: Avaliacao };

/** O check-out guardado no aparelho (CRM de campo): vai para a fila logo depois do check-in e sobe na mesma ordem. */
export type CorpoCheckoutFila = CheckoutInput & { visita_id: string; cliente_nome?: string };

/** Um pedido do aparelho que já foi mandado (ou está na fila): o que faz a visita que esperava por ele virar «pedido» (VU-30). */
export type PedidoDoAparelho = { cliente_id: string; dia: string; em: string; naFila: boolean };

type RascunhoDaVisita = { estado: string; cliente?: { id: string }; data_envio?: string; confirmado_em?: string; enviado_em?: string; mexido_em: string };

/**
 * Os rascunhos que valem para a visita: na fila, subindo ou já no sistema. Recusado, parado ou descartado não vale. O dia é o da
 * confirmação do vendedor (sem sinal, o pedido sobe depois).
 */
export const pedidosDoAparelho = (rascunhos: RascunhoDaVisita[]): PedidoDoAparelho[] =>
  rascunhos
    .filter((r) => r.cliente && (r.confirmado_em || r.data_envio) && ["na_fila", "enviando", "enviado"].includes(r.estado))
    .map((r) => ({ cliente_id: r.cliente!.id, dia: r.confirmado_em ? diaISO(r.confirmado_em) : r.data_envio!, em: r.confirmado_em ?? r.enviado_em ?? r.mexido_em, naFila: r.estado !== "enviado" }));

// a mesma regra do servidor (`vendas.MarcarVisitaComPedido`): mesmo cliente, pedido do dia da visita e feito depois do check-in (10 min de folga)
const pedidoDe = (pedidos: PedidoDoAparelho[], clienteId: string, dia: string, checkin: string | null | undefined) =>
  pedidos.find((p) => p.cliente_id === clienteId && p.dia === dia && Date.parse(p.em) >= Date.parse(checkin ?? "") - 600_000);

/** Sobrepõe à rota do servidor o que o aparelho já fez e ainda não subiu: a parada aparece visitada e «na fila». */
export function sobrepor(dias: DiaCampo[], pendentes: CorpoVisitaFila[], checkouts: CorpoCheckoutFila[] = [], pedidos: PedidoDoAparelho[] = []): DiaVisto[] {
  const saida = (id: string) => checkouts.find((c) => c.visita_id === id);
  return dias.map((d) => {
    const doDia = pendentes.filter((p) => diaISO(p.checkin_em) === d.data);
    const clientesDaRota = new Set(d.paradas.map((p) => p.cliente_id));
    const paradas: ParadaVista[] = d.paradas.map((p) => {
      const feita = doDia.find((x) => x.cliente_id === p.cliente_id);
      if (!feita && p.visita_id) {
        const co = saida(p.visita_id);
        if (co) return { ...p, resultado: co.resultado, em_andamento: false, checkoutNaFila: true };
        const ped = p.em_andamento && p.aguarda_pedido ? pedidoDe(pedidos, p.cliente_id, d.data, p.checkin_em) : undefined;
        return ped ? { ...p, resultado: "pedido" as const, em_andamento: false, naFila: ped.naFila } : p;
      }
      if (!feita || p.visita_id) return p;
      const co = saida(feita.id);
      const vendida = !co && !!feita.aguarda_pedido && !!pedidoDe(pedidos, p.cliente_id, d.data, feita.checkin_em);
      const andamento = feita.resultado === "em_andamento" && !co && !vendida;
      return { ...p, visita_id: feita.id, visita_status: feita.avaliacao?.status ?? "contestada", resultado: co?.resultado ?? (vendida ? "pedido" : feita.resultado), naFila: true, em_andamento: andamento, aguarda_pedido: andamento && !!feita.aguarda_pedido, checkoutNaFila: !!co, checkin_em: p.checkin_em ?? feita.checkin_em };
    });
    const feitasNoServidor = new Set(d.visitas.map((v) => v.id));
    const avulsas = doDia
      .filter((x) => !clientesDaRota.has(x.cliente_id) && !feitasNoServidor.has(x.id))
      .map((x) => ({ id: x.id, cliente_id: x.cliente_id, cliente_nome: x.cliente_nome ?? "Cliente", checkin_em: x.checkin_em, resultado: x.aguarda_pedido && pedidoDe(pedidos, x.cliente_id, d.data, x.checkin_em) ? "pedido" : x.resultado, status: x.avaliacao?.status ?? "contestada", motivo: x.avaliacao?.motivo ?? "" }));
    return { ...d, paradas, avulsas };
  });
}

/** Abre o app de mapas do aparelho já com o destino (Android: geo:, iPhone: Apple Maps, computador: OpenStreetMap). */
export function linkNavegar(p: { lat: number; lng: number; nome: string }): string {
  if (ehIOS()) return `https://maps.apple.com/?daddr=${p.lat},${p.lng}&q=${encodeURIComponent(p.nome)}`;
  if (typeof navigator !== "undefined" && /Android/i.test(navigator.userAgent)) return `geo:${p.lat},${p.lng}?q=${p.lat},${p.lng}(${encodeURIComponent(p.nome)})`;
  return `https://www.openstreetmap.org/directions?to=${p.lat}%2C${p.lng}`;
}

/** Sem coordenadas (ficha do cliente): os mapas procuram pelo endereço escrito. */
export function linkNavegarEndereco(endereco: string): string {
  const q = encodeURIComponent(endereco);
  if (ehIOS()) return `https://maps.apple.com/?daddr=${q}`;
  if (typeof navigator !== "undefined" && /Android/i.test(navigator.userAgent)) return `geo:0,0?q=${q}`;
  return `https://www.openstreetmap.org/search?query=${q}`;
}

export const telefoneLink = (t: string) => `tel:${t.replace(/[^\d+]/g, "")}`;
