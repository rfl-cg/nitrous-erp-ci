/** As declarações do access token (JWT), lidas no aparelho sem conferir a assinatura (quem confere é a API). Ilegível: nenhuma. */
export function declaracoesDoToken(token: string | null): Record<string, unknown> {
  try {
    const lidas: unknown = JSON.parse(atob(token!.split(".")[1]!.replace(/-/g, "+").replace(/_/g, "/")));
    return lidas && typeof lidas === "object" ? (lidas as Record<string, unknown>) : {};
  } catch {
    return {}; // melhor-esforço: token que não dá para ler não diz nada; o servidor segue conferindo tudo
  }
}
