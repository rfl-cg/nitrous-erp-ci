import { expect, type APIRequestContext } from "@playwright/test";

// O webhook da Evolution na pilha de E2E (rota pública, segredo em Authorization: Bearer). O segredo é o que `scripts/ci-local.sh` passa à API
// (NITROUS_WHATSAPP_WEBHOOK_SEGREDO); a instância é a do número da plataforma (WhatsApp simulado: `nitrous`).
export const SEGREDO_WEBHOOK_WA = "segredo-do-webhook-e2e-com-mais-de-32-caracteres";

/** Avisa a API que a Evolution mudou o estado da conexão do número da plataforma (WA-03). Só grava o estado e o sino; o número simulado não muda. */
export async function conexaoWhatsApp(request: APIRequestContext, base: string, estado: "open" | "connecting" | "close", instancia = "nitrous") {
  const r = await request.post(`${base}/v1/publico/whatsapp/evolution`, {
    data: { event: "connection.update", instance: instancia, data: { instance: instancia, state: estado, statusReason: 200 } },
    headers: { Authorization: `Bearer ${SEGREDO_WEBHOOK_WA}` },
  });
  expect(r.ok(), await r.text()).toBeTruthy();
}
