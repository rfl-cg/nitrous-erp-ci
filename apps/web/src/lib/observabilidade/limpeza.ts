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
