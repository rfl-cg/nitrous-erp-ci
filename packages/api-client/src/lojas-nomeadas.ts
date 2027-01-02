/**
 * TROCA-LOJA-63: as lojas que a própria gravação cita como sua: `loja_id` na consulta, ou `loja_id` / `loja_origem_id` no primeiro nível
 * do corpo JSON. É nelas que o servidor grava. Loja citada dentro de uma lista (padrão por loja, preço por loja) é cadastro, não destino.
 */
export function lojasNomeadas(url: string, corpo: string): string[] {
  const achadas = new Set(new URL(url).searchParams.getAll("loja_id"));
  try {
    const dados = JSON.parse(corpo) as Record<string, unknown> | null;
    for (const campo of ["loja_id", "loja_origem_id"]) if (typeof dados?.[campo] === "string") achadas.add(dados[campo]);
  } catch {
    // erro-silencioso: corpo vazio ou que não é JSON não cita loja nenhuma
  }
  achadas.delete("");
  return [...achadas];
}
