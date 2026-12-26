// Uma ação por vez para cada `nome`, pelo Web Locks (vale entre as abas do mesmo navegador). Sem a API (contexto sem HTTPS, navegador
// antigo) a ação roda direto, salvo com `filaNaAba`, que a põe numa fila de promessas da própria aba. Não reentra: quem está dentro não
// pede a mesma trava de novo.
const filas = new Map<string, Promise<unknown>>();

export function comTrava<T>(nome: string, acao: () => Promise<T>, filaNaAba = false): Promise<T> {
  const locks = typeof navigator !== "undefined" ? navigator.locks : undefined;
  if (locks) return locks.request(nome, acao) as unknown as Promise<T>;
  if (!filaNaAba) return acao();
  const vez = (filas.get(nome) ?? Promise.resolve()).then(acao);
  // melhor-esforço: o erro já vai para quem chamou; a fila só não pode parar nele
  filas.set(nome, vez.catch(() => undefined));
  return vez;
}
