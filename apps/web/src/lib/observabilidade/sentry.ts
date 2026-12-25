import * as Sentry from "@sentry/react";
import type { Schemas } from "@nitrous/api-client";

import { iniciarFila } from "./fila-relatos";
import { limparTransacao } from "./limpeza";
import { tagDoPedido } from "./pedido";

const uuid = /^[\da-f]{8}(?:-[\da-f]{4}){3}-[\da-f]{12}$/i;
const tiposDeErro = new Set(["Error", "TypeError", "RangeError", "ReferenceError", "SyntaxError",
  "URIError", "EvalError", "AggregateError", "DOMException", "ApiError"]);

export function idsDaSessao(token: string | null): Record<string, string> {
  if (!token) return {};
  try {
    // Os IDs servem só para correlacionar telemetria. A API continua validando o JWT.
    const payload = token.split(".")[1].replaceAll("-", "+").replaceAll("_", "/");
    const { sub, tid, lid } = JSON.parse(atob(payload));
    return Object.fromEntries(Object.entries({ usuario_id: sub, tenant_id: tid, loja_id: lid })
      .filter(([, id]) => typeof id === "string" && uuid.test(id)));
  } catch {
    // melhor-esforço: IDs só correlacionam telemetria; token ilegível vai sem eles
    return {};
  }
}

function arquivoDoBuild(valor?: string): string | undefined {
  if (!valor) return;
  try {
    const url = new URL(valor, location.origin);
    if (url.origin === location.origin && /^\/assets\/[\w.-]+\.js$/.test(url.pathname)) {
      return url.origin + url.pathname;
    }
  } catch {
    // melhor-esforço: Pilhas de bibliotecas externas e caminhos desconhecidos não vão no evento.
  }
}

// O Replay tem um envelope próprio e não passa por beforeSend. Sem a compressão
// do SDK, podemos retirar a URL do evento Meta do rrweb antes de enviá-lo.
const transporte: NonNullable<Parameters<typeof Sentry.init>[0]["transport"]> = (opcoes) => {
  const transport = Sentry.makeFetchTransport({ ...opcoes, fetchOptions: { referrerPolicy: "no-referrer" } });
  return {
    flush: transport.flush,
    send(envelope) {
      const trace = envelope[0].trace;
      if (trace && typeof trace === "object" && "transaction" in trace) delete trace.transaction;
      for (const item of envelope[1]) {
        if (item[0].type === "replay_event" && typeof item[1] === "object" && "replay_id" in item[1]) {
          const evento = item[1];
          delete evento.request;
          delete evento.user;
          delete evento.extra;
          delete evento.breadcrumbs;
          delete evento.contexts;
          evento.urls = [];
          evento.segment_names = [];
          delete evento.tags;
        }
        if (item[0].type === "replay_recording") {
          if (typeof item[1] !== "string") return Promise.resolve({});
          try {
            const quebra = item[1].indexOf("\n");
            if (quebra < 0) return Promise.resolve({});
            const eventos = JSON.parse(item[1].slice(quebra + 1));
            if (!Array.isArray(eventos)) return Promise.resolve({});
            for (const evento of eventos) {
              if (evento.type === 4) evento.data.href = location.origin;
            }
            item[1] = item[1].slice(0, quebra + 1) + JSON.stringify(eventos);
            item[0].length = new TextEncoder().encode(item[1]).length;
          } catch {
            return Promise.resolve({});
          }
        }
      }
      return transport.send(envelope);
    },
  };
};

export function iniciar(config: Schemas["ConfigWebObservabilidade"], token: () => string | null, tela?: () => string | undefined) {
  const rastrear = config.traces_sample_rate > 0;
  const api = new RegExp(`^${location.origin.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}/v1(?:/|[?#]|$)`);
  Sentry.init({
    dsn: config.dsn,
    environment: config.environment,
    release: config.release || undefined,
    transport: transporte,
    // sem isto o SDK pede ao Sentry para deduzir o IP de quem usa
    dataCollection: { userInfo: false },
    traceLifecycle: "static",
    tracesSampleRate: config.traces_sample_rate,
    tracePropagationTargets: rastrear ? [api] : [],
    replaysSessionSampleRate: 0,
    replaysOnErrorSampleRate: config.replays_on_error_sample_rate,
    integrations(padrao) {
      const integracoes = padrao.filter(({ name }) => name !== "BrowserSession");
      if (rastrear) {
        integracoes.push(Sentry.browserTracingIntegration({
          beforeStartSpan: (span) => ({ ...span, name: "Navegação" }),
        }));
      }
      if (config.replays_on_error_sample_rate > 0) {
        integracoes.push(Sentry.replayIntegration({
          maskAllText: true,
          maskAllInputs: true,
          blockAllMedia: true,
          block: ["input", "textarea", "select", "[contenteditable]", "canvas", "iframe"],
          maskAttributes: ["title", "placeholder", "aria-label", "aria-description", "aria-valuetext", "aria-placeholder", "aria-roledescription", "label", "download", "content", "alt", "href", "src", "srcset", "action", "value", "data-testid", "data-uid", "data-item"],
          networkCaptureBodies: false,
          beforeAddRecordingEvent: () => null,
          useCompression: false,
        }));
      }
      return integracoes;
    },
    beforeBreadcrumb(crumb) {
      // Não envia mensagens, URLs, atributos de elementos ou dados livres.
      return { category: crumb.category, type: crumb.type, level: crumb.level, timestamp: crumb.timestamp };
    },
    beforeSend(event, hint) {
      const { trace, replay, react, browser, os } = event.contexts ?? {};
      event.contexts = {
        react: typeof react?.componentStack === "string" ? {
          componentStack: react.componentStack.split("\n")
            .map((linha) => /^\s*(?:at|in) ([\w.$<>-]+)(?:\s|$)/.exec(linha)?.[1])
            .filter(Boolean).map((nome) => `    at ${nome}`).join("\n"),
        } : undefined,
        browser, os,
        trace: trace && { trace_id: trace.trace_id, span_id: trace.span_id },
        replay: replay && { replay_id: replay.replay_id },
      };
      const replayId = event.tags?.replayId;
      const ids = idsDaSessao(token());
      event.tags = { ...ids, ...tagDoPedido(hint?.originalException) };
      if (typeof replayId === "string" && /^[\da-f]{32}$/i.test(replayId)) event.tags.replayId = replayId;
      delete event.request;
      delete event.user;
      delete event.extra;
      delete event.message;
      delete event.logentry;
      delete event.transaction;
      // Só o modelo da rota (sem ids nem busca): vira o «culprit» do problema, ou seja, qual tela quebrou.
      const rota = tela?.();
      if (rota && /^\/[\w$./-]*$/.test(rota)) event.transaction = rota;
      // O id já vai na etiqueta; no campo «user» o Sentry conta quantas pessoas o problema atingiu.
      if (ids.usuario_id) event.user = { id: ids.usuario_id };
      delete event.modules;
      event.exception?.values?.forEach((ex) => {
        ex.type = ex.type && tiposDeErro.has(ex.type) ? ex.type : "Error";
        ex.value = undefined;
        if (ex.mechanism) delete ex.mechanism.data;
        if (ex.stacktrace?.frames) {
          ex.stacktrace.frames = ex.stacktrace.frames.map((f) => ({
            filename: arquivoDoBuild(f.filename),
            abs_path: arquivoDoBuild(f.abs_path),
            lineno: f.lineno,
            colno: f.colno,
            in_app: f.in_app,
          }));
        }
      });
      return event;
    },
    beforeSendTransaction: (event) => limparTransacao(event, idsDaSessao(token())),
  });
  Sentry.getClient()?.on("beforeSendEvent", (event) => {
    if (event.type !== "feedback") return;
    event.contexts = { feedback: event.contexts?.feedback };
    delete event.request;
    delete event.user;
    delete event.extra;
    delete event.breadcrumbs;
    delete event.transaction;
    event.tags = Object.fromEntries(Object.entries(event.tags ?? {}).filter(([chave, id]) =>
      ["tenant_id", "loja_id", "usuario_id"].includes(chave) && typeof id === "string" && uuid.test(id)));
  });
  iniciarFila(async (relato) => (await import("./enviar-relato")).enviarRelato(relato));
  return (erro: unknown, info: { componentStack?: string | null }) =>
    Sentry.captureReactException(erro, info, { contexts: { react: { componentStack: info.componentStack } } });
}
