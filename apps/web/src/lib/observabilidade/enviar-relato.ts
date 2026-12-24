import * as Sentry from "@sentry/react";
import type { Relato } from "./fila-relatos";

export function enviarRelato(relato: Relato): Promise<void> {
  const client = Sentry.getClient();
  if (!client) return Promise.reject(new Error("Sentry indisponível"));
  return new Promise((resolve, reject) => {
    const terminar = () => {
      clearTimeout(prazo);
      cancelar();
    };
    const cancelar = client.on("afterSendEvent", (event, response) => {
      if (event.event_id !== relato.id) return;
      terminar();
      const status = response?.statusCode ?? 0;
      if (status >= 200 && status < 300) resolve();
      else reject(Object.assign(new Error("Falha no envio do relato"), { status }));
    });
    const prazo = setTimeout(() => {
      terminar();
      reject(new Error("Tempo de envio excedido"));
    }, 12_000);
    try {
      const scope = new Sentry.Scope();
      scope.setClient(client);
      Sentry.captureFeedback({
        message: relato.mensagem,
        associatedEventId: relato.erroId,
        tags: relato.tags,
      }, {
        event_id: relato.id,
        attachments: relato.captura ? [{
          filename: "captura-mascarada.png",
          data: Uint8Array.from(atob(relato.captura), (c) => c.charCodeAt(0)),
          contentType: "image/png",
        }] : [],
      }, scope);
    } catch (erro) {
      terminar();
      reject(erro);
    }
  });
}
