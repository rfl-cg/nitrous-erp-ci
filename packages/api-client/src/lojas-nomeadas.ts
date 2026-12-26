/** TROCA-LOJA-63: as lojas que a própria gravação cita (`loja_id` na consulta ou no corpo JSON). É nelas que o servidor grava. */
export function lojasNomeadas(url: string, corpo: string): string[] {
  const achadas = new Set(new URL(url).searchParams.getAll("loja_id"));
  // o texto digitado vai escapado no JSON (\"loja_id\"), então não se confunde com o campo
  for (const m of corpo.matchAll(/"loja_id"\s*:\s*"([^"\\]+)"/g)) achadas.add(m[1]!);
  achadas.delete("");
  return [...achadas];
}
