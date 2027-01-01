// REG-01: o código da operação nasce na tela. Vai em `X-Request-Id`, volta na resposta e no aviso de erro, e é o que liga o
// registro da API, do banco e da fila. As repetições da mesma chamada levam o mesmo código.
export const CABECALHO_OPERACAO = "X-Request-Id";

// a regra do servidor (platform/reqid)
const valido = /^[A-Za-z0-9._-]{1,64}$/;

/** Põe o código da operação em quem ainda não tem. Com `Idempotency-Key` (a fila do aparelho), é ela: a mesma operação, o mesmo código. */
export function marcarOperacao(cabecalhos: Headers): void {
  if (cabecalhos.has(CABECALHO_OPERACAO)) return;
  const chave = cabecalhos.get("Idempotency-Key") ?? "";
  // sem `randomUUID` (http fora do localhost) o servidor gera o código
  const id = valido.test(chave) ? chave : globalThis.crypto?.randomUUID?.();
  if (id) cabecalhos.set(CABECALHO_OPERACAO, id);
}
