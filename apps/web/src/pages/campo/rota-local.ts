// Rota de visitas do Modo vendedor (LX-05): a rota baixada de manhã, o check-in por GPS e o que fica na fila sem sinal.
// Regras (prévia lx05-rotas, decisões do Rafael de 28 e 29/11/2026):
//  - a rota dos próximos 7 dias fica no aparelho (leitura com cache, como as formas de pagamento): sem sinal a lista e o check-in funcionam;
//  - o check-in vale num raio de 150 m do cliente (ajustável por cliente) e MARCA, nunca bloqueia: fora do raio, GPS impreciso ou sem GPS
//    a visita sobe «contestada» e o gestor decide;
//  - da posição só vai UM ponto, no momento do check-in. Nada acompanha o trajeto do vendedor (LGPD): a posição «você está aqui» do mapa
//    é pedida no toque e fica só na tela;
//  - o check-in entra na mesma fila do pedido (`filaCampo`), com o id da visita como chave de idempotência: reenviar não duplica.
import type { Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef } from "react";
import { comCache } from "../../lib/offline/leituras";
import type { Escopo } from "../../lib/offline/armazem";
import { filaCampo, type ItemFila } from "../../lib/offline/fila";
import { ehErroDeRede } from "../../lib/offline/rede";
import { api } from "../../lib/session";
import { estadoDaLista } from "../../ui/ErroCarregar";
import { useFila } from "./fila-campo";
import { hojeISO } from "../../lib/datas.ts";
import { novoId } from "../../lib/id";
import { sobrepor, type Avaliacao, type CorpoCheckoutFila, type CorpoVisitaFila, type Posicao } from "./rota-calculo";

// TEST-91: as contas puras moram em `rota-calculo.ts` (carregam no Node, sem React nem `session`); daqui saem as mesmas exportações de sempre.
export { avaliar, distanciaM, linkNavegar, sobrepor, telefoneLink } from "./rota-calculo";
export type { Avaliacao, ConfigRotas, CorpoCheckoutFila, CorpoVisitaFila, DiaCampo, DiaVisto, ParadaRota, ParadaVista, Posicao, VisitaInput, VisitaPendente } from "./rota-calculo";

export type RotaCampo = Schemas["RotaCampo"];
export type ItemChecklist = Schemas["ItemChecklist"];
export type Cliente360 = Schemas["Cliente360"];
export type { CheckoutInput } from "./rota-calculo";

export type ErroGps = "negado" | "indisponivel" | "tempo";

/** Um ponto do GPS, só agora (nunca fica vigiando). `maximumAge: 0`: o check-in não aceita uma posição velha. */
export function lerPosicao(tempoMs = 15_000): Promise<Posicao | ErroGps> {
  return new Promise((resolve) => {
    if (typeof navigator === "undefined" || !navigator.geolocation) return resolve("indisponivel");
    navigator.geolocation.getCurrentPosition(
      (p) => resolve({ lat: p.coords.latitude, lng: p.coords.longitude, precisao_m: p.coords.accuracy }),
      (e) => resolve(e.code === e.PERMISSION_DENIED ? "negado" : e.code === e.TIMEOUT ? "tempo" : "indisponivel"),
      { enableHighAccuracy: true, timeout: tempoMs, maximumAge: 0 },
    );
  });
}

export const DIAS_BAIXADOS = 7;

const pendentesDe = (itens: ItemFila[]): CorpoVisitaFila[] => itens.filter((i) => i.tipo === "visita" && i.estado !== "revisao").map((i) => i.corpo as CorpoVisitaFila);
const checkoutsDe = (itens: ItemFila[]): CorpoCheckoutFila[] => itens.filter((i) => i.tipo === "checkout" && i.estado !== "revisao").map((i) => i.corpo as CorpoCheckoutFila);

/**
 * A rota do vendedor: pergunta ao servidor e guarda; sem sinal devolve a última guardada. Quando o que estava na fila sobe, a lista é
 * lida de novo (as paradas deixam de ser «na fila»).
 */
export function useRotaCampo(e: Escopo | undefined) {
  const fila = useFila(e);
  const qc = useQueryClient();
  const pendentes = useMemo(() => pendentesDe(fila), [fila]);
  const checkouts = useMemo(() => checkoutsDe(fila), [fila]);
  const chave = e ? `${e.user_id}:${e.loja_id}` : "";
  const q = useQuery({
    queryKey: ["campo", "rota", chave],
    enabled: !!e,
    retry: false,
    staleTime: 30_000,
    queryFn: () => comCache<RotaCampo>(e!, "rota-campo", () => api.call(api.client.GET("/campo/rota", { params: { query: { dias: DIAS_BAIXADOS } } }))),
  });
  const antes = useRef({ visitas: pendentes.length, checkouts: checkouts.length });
  useEffect(() => {
    if (pendentes.length < antes.current.visitas || checkouts.length < antes.current.checkouts) void qc.invalidateQueries({ queryKey: ["campo", "rota"] });
    antes.current = { visitas: pendentes.length, checkouts: checkouts.length };
  }, [pendentes.length, checkouts.length, qc]);
  const dias = useMemo(() => (q.data ? sobrepor(q.data.dias, pendentes, checkouts) : []), [q.data, pendentes, checkouts]);
  // nada guardado no aparelho (TD-ERRO-LISTAS-e): sem sinal é a «Rota ainda não baixada», como sempre; com sinal o servidor falhou
  // e a tela mostra o erro com o motivo e «Tentar de novo» (antes pedia para abrir «com sinal» mesmo com sinal)
  const falha = estadoDaLista(q, false) === "erro" ? (ehErroDeRede(q.error) ? ("sem-sinal" as const) : ("erro" as const)) : null;
  return { ...q, rota: q.data, dias, pendentes, hoje: dias.find((d) => d.data === hojeISO()), falha };
}

// ---------- Check-in ----------

export type DadosCheckin = {
  cliente_id: string;
  cliente_nome: string;
  rota_id?: string | null;
  pos: Posicao | null;
  avaliacao: Avaliacao;
  checklist: ItemChecklist[];
  resultado: "pedido" | "sem_pedido" | "em_andamento";
  motivo_sem_pedido?: string;
  proxima_visita?: string;
  justificativa?: string;
  definir_ancora?: boolean;
  foto?: string;
};

/** O check-in vira um item da fila (sobe agora, se houver sinal, ou quando o sinal voltar). */
export async function enfileirarVisita(e: Escopo, d: DadosCheckin): Promise<string> {
  const id = novoId();
  const corpo: CorpoVisitaFila = {
    id,
    cliente_id: d.cliente_id,
    rota_id: d.rota_id ?? undefined,
    checkin_em: new Date().toISOString(),
    lat: d.pos?.lat,
    lng: d.pos?.lng,
    precisao_m: d.pos ? Math.round(d.pos.precisao_m * 10) / 10 : undefined,
    justificativa: d.justificativa?.trim() || undefined,
    checklist: d.checklist,
    resultado: d.resultado,
    motivo_sem_pedido: d.resultado === "sem_pedido" ? d.motivo_sem_pedido : undefined,
    proxima_visita: d.proxima_visita || undefined,
    definir_ancora: d.definir_ancora || undefined,
    foto: d.foto,
    cliente_nome: d.cliente_nome,
    avaliacao: d.avaliacao,
  };
  await filaCampo(e).enfileirar({ tipo: "visita", metodo: "POST", caminho: "/campo/visitas", corpo, idempotency_key: id });
  try {
    void navigator.storage?.persist?.();
  } catch {
    // melhor-esforço: sem a API: só não pede
  }
  return id;
}

/** O check-out entra na fila depois do check-in (a fila sobe na ordem): a visita fecha com resultado, nota, motivo e a duração. */
export async function enfileirarCheckout(e: Escopo, d: { visita_id: string; cliente_nome?: string; resultado: "pedido" | "sem_pedido"; motivo_sem_pedido?: string; nota?: string; proxima_visita?: string }): Promise<void> {
  const corpo: CorpoCheckoutFila = {
    visita_id: d.visita_id,
    cliente_nome: d.cliente_nome,
    checkout_em: new Date().toISOString(),
    resultado: d.resultado,
    motivo_sem_pedido: d.resultado === "sem_pedido" ? d.motivo_sem_pedido : undefined,
    nota: d.nota?.trim() || undefined,
    proxima_visita: d.proxima_visita || undefined,
  };
  await filaCampo(e).enfileirar({ tipo: "checkout", metodo: "POST", caminho: `/campo/visitas/${d.visita_id}/checkout`, corpo, idempotency_key: novoId() });
}

// ---------- Foto da fachada ----------

/** Reduz a foto no aparelho (lado maior 1024 px, JPEG) até caber nos 400 KB que o servidor aceita. */
export async function fotoParaJpeg(arquivo: Blob): Promise<string> {
  const bmp = await createImageBitmap(arquivo);
  const escala = Math.min(1, 1024 / Math.max(bmp.width, bmp.height));
  const c = document.createElement("canvas");
  c.width = Math.max(1, Math.round(bmp.width * escala));
  c.height = Math.max(1, Math.round(bmp.height * escala));
  c.getContext("2d")!.drawImage(bmp, 0, 0, c.width, c.height);
  bmp.close?.();
  for (const q of [0.72, 0.6, 0.48, 0.36]) {
    const url = c.toDataURL("image/jpeg", q);
    if (Math.floor(((url.length - 23) * 3) / 4) <= 380 * 1024) return url;
  }
  throw new Error("A foto ficou grande demais. Tire outra.");
}

// ---------- Apps de mapa e telefone ----------

export const rotuloMotivo: Record<string, string> = {
  fora_do_raio: "fora do raio do cliente",
  gps_impreciso: "GPS impreciso",
  sem_gps: "sem GPS",
  sem_ancora: "cliente sem ponto no mapa",
  ancora_nova: "ponto do cliente novo, a confirmar",
  ancora_corrigida: "ponto do cliente corrigido, a confirmar",
};

export const MOTIVOS_SEM_PEDIDO = ["Comprador ausente", "Estoque cheio", "Preço", "Loja fechada", "Já comprou com outro", "Outro"];
