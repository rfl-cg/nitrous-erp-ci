// Sobe o check-in da fila do campo (LX-05). Fica à parte de `rota-local` para a fila (`fila-campo`) não importar a tela.
import type { Schemas } from "@nitrous/api-client";
import { daLoja, envioFalhou } from "../../lib/offline/envio";
import type { Envio, ItemFila } from "../../lib/offline/fila";
import { qc } from "../../lib/query-client";
import { api } from "../../lib/session";

/** A rota guardada ficou velha. Sai daqui, e não só da tela (`useRotaCampo`): o envio pode terminar na troca de «Hoje» para «Minha rota», sem nenhuma das duas aberta para ver a fila diminuir. */
const rotaMudou = () => void qc.invalidateQueries({ queryKey: ["campo", "rota"] });

type CorpoVisita = Schemas["VisitaInput"] & { cliente_nome?: string; avaliacao?: unknown };

/** Sobe um check-in da fila. 5xx, 429, 408, 409 (ainda em processamento) e 401 tentam de novo (`envioFalhou`); o resto (422…) vai para «precisa de revisão» e nunca some. */
export async function enviarVisita(item: ItemFila): Promise<Envio> {
  const { cliente_nome: _n, avaliacao: _a, ...corpo } = item.corpo as CorpoVisita;
  try {
    await api.call(api.client.POST("/campo/visitas", { body: corpo, params: { header: { "Idempotency-Key": item.idempotency_key } }, headers: daLoja(item.loja_id) }));
    rotaMudou();
    return { ok: true };
  } catch (x) {
    return envioFalhou(x);
  }
}

type CorpoCheckout = Schemas["CheckoutInput"] & { visita_id: string; cliente_nome?: string };

/** Sobe o check-out da fila (só depois do check-in: `checkinNaFila`). Visita que o servidor não conhece (404: o check-in foi descartado) vai para «precisa de revisão». */
export async function enviarCheckout(item: ItemFila): Promise<Envio> {
  const { visita_id, cliente_nome: _n, ...corpo } = item.corpo as CorpoCheckout;
  try {
    await api.call(api.client.POST("/campo/visitas/{id}/checkout", { params: { path: { id: visita_id }, header: { "Idempotency-Key": item.idempotency_key } }, body: corpo, headers: daLoja(item.loja_id) }));
    rotaMudou();
    return { ok: true };
  } catch (x) {
    return envioFalhou(x);
  }
}
