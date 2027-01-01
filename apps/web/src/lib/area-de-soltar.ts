/**
 * Parte pura da `<AreaDeSoltar>` (DUP-241): as decisões que não dependem do DOM, para o teste de unidade cobrir.
 * O componente está em `ui/AreaDeSoltar.tsx`.
 */

/** A tecla abre o seletor de arquivos? Enter e espaço, como num botão; desabilitada, nunca. */
export function teclaAbreSeletor(tecla: string, desabilitada = false): boolean {
  if (desabilitada) return false;
  return tecla === "Enter" || tecla === " " || tecla === "Spacebar";
}

/**
 * Os arquivos que a área entrega a quem a usa: todos quando aceita vários; senão só o primeiro (o resto é ignorado,
 * como faziam as telas com `files[0]`). Lista vazia (soltou algo que não é arquivo ou cancelou o seletor) entrega `[]`.
 */
export function arquivosEntregues<T = File>(files: ArrayLike<T> | null | undefined, multiplo = false): T[] {
  const todos = Array.from(files ?? []);
  return multiplo ? todos : todos.slice(0, 1);
}
