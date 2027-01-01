import type { ReactNode } from "react";
import { CheckCircle, Prohibit, Trash, X } from "@phosphor-icons/react";
import { contagemSelecionados, plural } from "../lib/format";

export type AcaoMassa = "ativar" | "inativar" | "excluir";

type PropsMassa = {
  quantidade: number;
  podeEditar: boolean;
  podeExcluir: boolean;
  onAcao: (acao: AcaoMassa) => void;
  confirm: (titulo: string, mensagem: string, acao?: string, perigo?: boolean) => Promise<boolean>;
  confirmarExclusao: { nome: string; plural: string; detalhe: string };
  extrasEditar?: ReactNode;
  extras?: ReactNode;
};

/** A confirmação do «Excluir» em massa, a mesma na barra, no menu e na folha do celular. */
export const confirmaExclusao = ({ quantidade, confirm: perguntar, confirmarExclusao }: Pick<PropsMassa, "quantidade" | "confirm" | "confirmarExclusao">) =>
  perguntar(`Excluir ${quantidade} ${plural(quantidade, confirmarExclusao.nome, confirmarExclusao.plural)}?`, confirmarExclusao.detalhe, "Excluir", true);

/**
 * DUP-255: barra de ações em massa das listas do computador (Itens e Pessoas): contagem, Ativar, Inativar, o que a lista acrescenta,
 * Excluir (com confirmação) e Limpar seleção. A tela decide quando mostrá-la (`modo !== "celular"`), executa a ação (`onAcao`) e traz o
 * `confirm` do seu `useConfirm`. O celular usa a barra de `ListaCartoes` (`lote`), que fala a mesma contagem (`contagemSelecionados`),
 * com o menu `MenuMassa`.
 * - `extrasEditar`: botões que só quem pode editar vê, depois de Inativar (Trocar grupo, Trocar vendedor…).
 * - `extras`: botões depois do bloco de editar e antes de Excluir, sem exigir permissão (as «Etiquetas» de Itens).
 */
export function BarraMassa(props: PropsMassa & { onLimpar: () => void }) {
  const { quantidade, podeEditar, podeExcluir, onAcao, extrasEditar, extras, onLimpar } = props;
  return (
    <div className={`bulk ${quantidade ? "open" : ""}`} role="toolbar" aria-label="Ações em massa">
      <span className="count">{contagemSelecionados(quantidade)}</span>
      {podeEditar && (
        <>
          <button onClick={() => onAcao("ativar")}>
            <CheckCircle className="ic" />
            Ativar
          </button>
          <button onClick={() => onAcao("inativar")}>
            <Prohibit className="ic" />
            Inativar
          </button>
          {extrasEditar}
        </>
      )}
      {extras}
      {podeExcluir && (
        <button
          onClick={async () => {
            if (await confirmaExclusao(props)) onAcao("excluir");
          }}
        >
          <Trash className="ic" />
          Excluir
        </button>
      )}
      <button onClick={onLimpar} aria-label="Limpar seleção">
        <X className="ic" />
      </button>
    </div>
  );
}

/**
 * DUP-258: as mesmas ações no menu «Ações» do celular (o `lote` do `ListaCartoes`), em botões `.it`. Fecha o menu (`fechar`) antes da
 * ação e antes da confirmação; o que vem em `extrasEditar` e `extras` fecha por conta própria.
 */
export function MenuMassa(props: PropsMassa & { fechar: () => void }) {
  const { podeEditar, podeExcluir, onAcao, extrasEditar, extras, fechar } = props;
  return (
    <>
      {podeEditar && (
        <>
          <button className="it" onClick={() => (fechar(), onAcao("ativar"))}><CheckCircle className="ic" />Ativar</button>
          <button className="it" onClick={() => (fechar(), onAcao("inativar"))}><Prohibit className="ic" />Inativar</button>
          {extrasEditar}
        </>
      )}
      {extras}
      {podeExcluir && (
        <button className="it" onClick={async () => {
          fechar();
          if (await confirmaExclusao(props)) onAcao("excluir");
        }}><Trash className="ic" />Excluir</button>
      )}
    </>
  );
}
