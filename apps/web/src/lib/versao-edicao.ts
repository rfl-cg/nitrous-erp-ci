import { ApiError } from "@nitrous/api-client";
import { useEffect, useRef, useState, type SetStateAction } from "react";

export function acaoConflitoDeEdicao(erro: ApiError, recarregar = () => window.location.reload()) {
  if (erro.status === 409 && erro.ehProblema("versao_desatualizada")) {
    return { rotulo: "Recarregar", aoTocar: recarregar, duracaoMs: 30_000 };
  }
}

/**
 * DUP-214: a ação «Recarregar» do `toast` quando `e` é o conflito de versão (409 `versao_desatualizada`); senão `undefined`.
 * Único lugar de `instanceof ApiError` + `acaoConflitoDeEdicao` (guarda em `scripts/check-conflito-edicao.mjs`).
 */
export const acaoDoConflito = (e: unknown, recarregar?: () => void) => (e instanceof ApiError ? acaoConflitoDeEdicao(e, recarregar) : undefined);

/**
 * DUP-216: o «Recarregar» do conflito de edição das telas de cadastro auxiliar — refaz a consulta da lista e acha o registro `id` nela.
 * `undefined`: a consulta falhou (a tela não mexe em nada); `null`: o registro não existe mais (a tela fecha o editor);
 * senão, o registro atualizado. `achar` acrescenta uma condição à busca (ex.: `item.entidade in ENT`).
 * Único lugar de `await x.refetch()` + `isSuccess` + `data.find` (guarda em `scripts/check-conflito-edicao.mjs`).
 */
export async function registroAtualizado<R extends { id: string }>(
  consulta: { refetch: () => Promise<{ isSuccess: boolean; data?: readonly R[] }> },
  id: string | undefined,
  achar?: (registro: R) => boolean,
): Promise<R | null | undefined> {
  const atualizado = await consulta.refetch();
  if (!atualizado.isSuccess) return undefined;
  return atualizado.data?.find((item) => item.id === id && (!achar || achar(item))) ?? null;
}

export function precondicaoDaColecao(itens: ReadonlyArray<{ id: string; atualizado_em: string; ordem: number }> | undefined) {
  return {
    versoes: Object.fromEntries((itens ?? []).map(({ id, atualizado_em }) => [id, atualizado_em])),
    ordens: Object.fromEntries((itens ?? []).map(({ id, ordem }) => [id, ordem])),
  };
}

export function useEditorVersionado<T extends { id?: string }, R extends { id: string }>(
  lista: readonly R[] | undefined,
  paraEditor: (registro: R) => T,
) {
  const [edit, definirEdit] = useState<T | null>(null);
  const [alterado, marcarAlterado] = useState(false);
  const registro = lista?.find((item) => item.id === edit?.id);
  const sincronizado = useRef<R | undefined>(undefined);

  useEffect(() => {
    if (!alterado && registro && sincronizado.current !== registro) {
      sincronizado.current = registro;
      definirEdit(paraEditor(registro));
    }
  }, [alterado, registro, paraEditor]);

  const setEdit = (valor: T | null) => {
    sincronizado.current = lista?.find((item) => item.id === valor?.id);
    marcarAlterado(false);
    definirEdit(valor);
  };
  const alterar = (valor: SetStateAction<T | null>) => {
    marcarAlterado(true);
    definirEdit(valor);
  };
  return { edit, setEdit, alterar };
}
