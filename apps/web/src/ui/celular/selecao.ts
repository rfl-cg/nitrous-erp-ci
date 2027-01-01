// Seleção de linhas da ListaCelular: ligada ou não, e os ids marcados. Puro (`apps/web/tests/celular-selecao.test.mjs`).

export type EstadoSelecao = { ativa: boolean; marcados: ReadonlySet<string> };

export const SEM_SELECAO: EstadoSelecao = { ativa: false, marcados: new Set() };

/** Liga a seleção; com `id`, já começa com ele marcado (segurar uma linha). */
export const entrar = (id?: string): EstadoSelecao => ({ ativa: true, marcados: new Set(id === undefined ? [] : [id]) });

/** Marca ou desmarca. Desmarcar o último não sai do modo: quem sai é o «Fechar». */
export function alternar(estado: EstadoSelecao, id: string): EstadoSelecao {
  const marcados = new Set(estado.marcados);
  if (!marcados.delete(id)) marcados.add(id);
  return { ativa: true, marcados };
}

/** Marca todos os `ids` (os carregados); se já estavam todos, desmarca. */
export function alternarTodos(estado: EstadoSelecao, ids: readonly string[]): EstadoSelecao {
  const todos = ids.length > 0 && ids.every((id) => estado.marcados.has(id));
  return { ativa: true, marcados: new Set(todos ? [] : ids) };
}
