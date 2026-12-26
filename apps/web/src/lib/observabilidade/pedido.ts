// OBS-08b: a tag `request_id` do evento do Sentry, para achar no log a requisição que falhou. Só o id vai (nada de mensagem);
// o formato é o que a API aceita no `X-Request-Id` (OBS-07), e qualquer outra coisa fica de fora. Sem imports: o teste carrega sozinho.
export function tagDoPedido(erro: unknown): Record<string, string> {
  const id = (erro as { requestId?: unknown } | null | undefined)?.requestId;
  return typeof id === "string" && /^[A-Za-z0-9._-]{1,64}$/.test(id) ? { request_id: id } : {};
}
