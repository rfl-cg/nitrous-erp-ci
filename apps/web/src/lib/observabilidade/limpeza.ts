import type { init } from "@sentry/react";

type TransactionEvent = Parameters<NonNullable<Parameters<typeof init>[0]["beforeSendTransaction"]>>[0];

export function limparTransacao(event: TransactionEvent, tags: Record<string, string>) {
  const { trace } = event.contexts ?? {};
  event.contexts = trace ? { trace: { trace_id: trace.trace_id, span_id: trace.span_id, op: trace.op } } : {};
  event.transaction = "Navegação";
  event.spans = event.spans?.map(({ trace_id, span_id, parent_span_id, op, start_timestamp, timestamp, status }) => ({
    trace_id, span_id, parent_span_id, op, start_timestamp, timestamp, status, data: {},
  }));
  event.tags = tags;
  delete event.request;
  delete event.user;
  delete event.extra;
  return event;
}

/** Põe as etiquetas e, no lugar de qualquer dado de usuário, só o id: é por ele que o Sentry conta quantas pessoas o problema atingiu. */
export function identificar(event: { tags?: Record<string, unknown>; user?: object }, ids: Record<string, string>, extra: Record<string, string> = {}) {
  event.tags = { ...ids, ...extra };
  delete event.user;
  if (ids.usuario_id) event.user = { id: ids.usuario_id };
}

// Ruído que não vira evento. A lista do servidor (api/internal/plataforma/sentry-ignorar.json) não alcança os eventos do navegador,
// que saem sem a mensagem e com a rota no lugar do arquivo; por isso o filtro é aqui, antes da limpeza. O teste confere os dois.
const extensao = /^(?:chrome|moz|safari|safari-web)-extension:/;
const falhaDeRede = /^(?:Failed to fetch|Load failed|NetworkError when attempting to fetch resource)\.?(?: \([^()\s]+\))?$/;
const resize = /^ResizeObserver loop (?:limit exceeded|completed with undelivered notifications)/;

type Excecao = { type?: string; value?: string; stacktrace?: { frames?: { filename?: string }[] } };

/**
 * Extensão do navegador, rede que caiu ou o aviso do ResizeObserver: nada disso é erro da tela. Só olha o erro lançado (o último
 * da cadeia) e, na pilha, o ponto onde ele nasceu: uma extensão que apenas embrulha uma chamada nossa não esconde o nosso erro.
 */
export function ehRuido(valores: Excecao[] | undefined): boolean {
  const erro = valores?.at(-1);
  if (!erro) return false;
  const mensagem = erro.value ?? "";
  const origem = erro.stacktrace?.frames?.findLast((f) => f.filename && !["<anonymous>", "[native code]"].includes(f.filename))?.filename;
  if (origem ? extensao.test(origem) : /(?:chrome|moz|safari|safari-web)-extension:\/\//.test(mensagem)) return true;
  return (erro.type === "TypeError" && falhaDeRede.test(mensagem)) || resize.test(mensagem);
}
