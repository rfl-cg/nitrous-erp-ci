import { DotsSixVertical } from "@phosphor-icons/react";
import { useEffect, useState } from "react";
import { acaoDoConflito } from "../lib/versao-edicao";
import { msgErroSimples } from "../lib/erro";
import { useModoUI } from "../shell/modo-ui";
import { useToast } from "./ui";

/**
 * Arrastar linhas para ordenar (situações, categorias da DRE etc.): a lista em ordem, as
 * propriedades das linhas arrastáveis (com o destaque `drag-over`), o `mover` do toque e os
 * botões «Subir/Descer».
 *
 * `podeEditar` é a permissão de reordenar da tela: sem ela as linhas não são arrastáveis, os
 * botões do toque não aparecem e `mover`/`soltar` não fazem nada (o servidor recusaria). A
 * permissão fica aqui, e não em cada chamada de `props`/`controles`, para a tela não esquecer
 * de olhá-la (UX-41).
 *
 * `controles(id, nome, { classe })`: com `classe`, os botões do toque saem dentro de um
 * `<div className={classe}>` (o ícone de arrastar sai sem o invólucro), para a tela não repetir
 * a condição do toque e da permissão só para decidir o invólucro (UX-42).
 *
 * `gravar` recebe os ids na nova ordem e **precisa lançar** quando falhar; a ordem local só
 * muda depois que ele conclui. `aoFalhar` troca o aviso padrão (`msgErroSimples`, com a ação de
 * conflito de edição quando o erro é `ApiError`) por outro tratamento.
 */
export function useOrdem<T extends { id: string }>(
  itens: T[] | undefined,
  gravar: (ids: string[]) => Promise<unknown>,
  podeEditar: boolean,
  aoFalhar?: (e: unknown) => void,
) {
  const toque = useModoUI() !== "desktop";
  const toast = useToast();
  const [ordem, setOrdem] = useState<string[]>([]);
  const [arrastando, setArrastando] = useState<string | null>(null);
  const [sobre, setSobre] = useState<string | null>(null);
  useEffect(() => setOrdem((itens ?? []).map((s) => s.id)), [itens]);
  const porId = Object.fromEntries((itens ?? []).map((s) => [s.id, s]));
  const aplicar = async (nova: string[]) => {
    try {
      await gravar(nova);
      setOrdem(nova);
    } catch (e) {
      if (aoFalhar) aoFalhar(e);
      else toast(msgErroSimples(e, "Não foi possível reordenar."), "erro", acaoDoConflito(e));
    }
  };
  const soltar = async (alvo: string) => {
    if (!podeEditar || !arrastando || arrastando === alvo) return;
    const nova = ordem.filter((x) => x !== arrastando);
    nova.splice(nova.indexOf(alvo), 0, arrastando);
    setArrastando(null);
    setSobre(null);
    await aplicar(nova);
  };
  const props = (id: string) => ({
    draggable: podeEditar,
    onDragStart: () => setArrastando(id),
    onDragOver: (e: React.DragEvent) => (e.preventDefault(), setSobre(id)),
    onDragLeave: () => setSobre(null),
    onDrop: () => soltar(id),
    className: sobre === id && arrastando !== id ? "drag-over" : "",
  });
  const mover = async (id: string, delta: number) => {
    if (!podeEditar) return;
    const nova = [...ordem];
    const i = nova.indexOf(id);
    if (i < 0 || i + delta < 0 || i + delta >= nova.length) return;
    [nova[i], nova[i + delta]] = [nova[i + delta], nova[i]];
    await aplicar(nova);
  };
  const controles = (id: string, nome: string, opcoes?: { classe?: string }) => {
    if (!toque || !podeEditar) return <DotsSixVertical className="ic" />;
    const botoes = [-1, 1].map(delta => <button key={delta} className="btn"
      aria-label={`${delta < 0 ? "Subir" : "Descer"} ${nome}`}
      disabled={ordem.indexOf(id) + delta < 0 || ordem.indexOf(id) + delta >= ordem.length}
      onClick={() => mover(id, delta)}>{delta < 0 ? "Subir" : "Descer"}</button>);
    return opcoes?.classe ? <div className={opcoes.classe}>{botoes}</div> : <>{botoes}</>;
  };
  return { controles, itens: ordem.map((id) => porId[id]).filter(Boolean) as T[], props };
}
