// UX-04: o menu «Visões» do cabeçalho de toda lista com visões salvas. Um componente só: a lista diz como captar os
// filtros, colunas e ordem de agora e como aplicar os de uma visão; o resto (nomear, compartilhar, padrão, apagar) é daqui.
import { BookmarkSimple, Star, Trash } from "@phosphor-icons/react";
import { useEffect, useRef, useState } from "react";
import { useVisoes, type ConfigVisao, type TelaVisao, type Visao } from "../lib/useVisoes";
import { msgErroSimples } from "../lib/erro";
import { useCan } from "../lib/session";
import { Popover, useConfirm, useToast } from "./ui";
import "./visoes.css";

export type VisoesMenuProps = {
  tela: TelaVisao;
  /** Junta os filtros, colunas e ordem que a lista mostra agora. */
  captar: () => ConfigVisao;
  /** Põe a lista como a visão diz; `null` volta ao jeito normal da lista. */
  aplicar: (config: ConfigVisao | null, id: string | null) => void;
  /** A lista reabre como a pessoa a deixou, com esta visão (ou nenhuma): a padrão não é aplicada por cima. */
  retomada?: { id: string | null };
};

export default function VisoesMenu({ tela, captar, aplicar, retomada }: VisoesMenuProps) {
  const { visoes, carregada, indisponivel, salvar, apagar, padraoId, marcarPadrao } = useVisoes(tela);
  const [atual, setAtual] = useState<string | null>(retomada?.id ?? null);
  // a confirmação fica fora do Popover: no computador o clique nela é «fora» do menu, que fecharia e a levaria junto
  const { confirm, node } = useConfirm();
  const aplicouPadrao = useRef(!!retomada);
  const aplicarRef = useRef(aplicar);
  aplicarRef.current = aplicar;
  // a visão padrão abre sozinha, uma vez por abertura da lista
  useEffect(() => {
    if (aplicouPadrao.current || !carregada || !padraoId) return;
    const v = visoes.find((x) => x.id === padraoId);
    if (!v) return;
    aplicouPadrao.current = true;
    setAtual(v.id);
    aplicarRef.current(v.config, v.id);
  }, [carregada, padraoId, visoes]);
  if (indisponivel) return null;
  const escolhida = visoes.find((v) => v.id === atual);
  return (
    <>
    <Popover
      align="right"
      titulo="Visões"
      trigger={({ toggle, ref, open }) => (
        <button ref={ref} className={`chip ${escolhida ? "on" : ""}`} onClick={toggle} aria-expanded={open} data-testid="visoes-botao">
          <BookmarkSimple className="ic" />
          {escolhida ? escolhida.nome : "Visões"}
        </button>
      )}
    >
      {(fechar) => (
        <Painel
          visoes={visoes}
          atual={atual}
          padraoId={padraoId}
          salvar={salvar.mutateAsync}
          apagar={apagar.mutateAsync}
          marcarPadrao={marcarPadrao}
          confirm={confirm}
          captar={captar}
          escolher={(v) => {
            setAtual(v?.id ?? null);
            aplicar(v?.config ?? null, v?.id ?? null);
            fechar();
          }}
        />
      )}
    </Popover>
    {node}
    </>
  );
}

type SalvarFn = ReturnType<typeof useVisoes>["salvar"]["mutateAsync"];

function Painel({ visoes, atual, padraoId, salvar, apagar, marcarPadrao, confirm, captar, escolher }: {
  visoes: Visao[];
  atual: string | null;
  padraoId: string | null;
  salvar: SalvarFn;
  apagar: (id: string) => Promise<unknown>;
  marcarPadrao: (id: string | null) => void;
  confirm: ReturnType<typeof useConfirm>["confirm"];
  captar: () => ConfigVisao;
  escolher: (v: Visao | null) => void;
}) {
  const can = useCan();
  const toast = useToast();
  const [nome, setNome] = useState("");
  const [equipe, setEquipe] = useState(false);
  const [erro, setErro] = useState("");
  const minha = visoes.find((v) => v.id === atual && v.minha);
  const guardar = async (id?: string) => {
    setErro("");
    const base = id ? visoes.find((v) => v.id === id) : undefined;
    try {
      const v = await salvar({ id, nome: base?.nome ?? nome.trim(), config: captar(), compartilhada: base ? base.compartilhada : equipe });
      toast(id ? "Visão atualizada" : "Visão salva");
      if (!id) {
        setNome("");
        escolher(v);
      }
    } catch (e) {
      setErro(msgErroSimples(e, "Não foi possível salvar a visão."));
    }
  };
  const excluir = async (v: Visao) => {
    if (!(await confirm(`Excluir a visão «${v.nome}»?`, v.compartilhada ? "A equipe deixa de ter acesso a ela." : "Esta ação não pode ser desfeita.", "Excluir", true))) return;
    try {
      await apagar(v.id);
      if (padraoId === v.id) marcarPadrao(null);
      if (atual === v.id) escolher(null);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  return (
    <div className="visoes">
      <div className="vh">Visões salvas</div>
      <div className="vl">
        <button className="vn" onClick={() => escolher(null)} aria-current={atual === null} data-testid="visao-normal">
          <span>Visão normal</span>
        </button>
      </div>
      {visoes.length === 0 && <div className="vvazio">Nenhuma visão salva ainda.</div>}
      {visoes.map((v) => (
        <div className="vl" key={v.id}>
          <button className="vn" onClick={() => escolher(v)} aria-current={atual === v.id} data-testid="visao-item">
            <span>{v.nome}</span>
            {v.compartilhada && <small>{v.minha ? "Equipe" : `de ${v.dono}`}</small>}
          </button>
          <button className="icon-btn" onClick={() => marcarPadrao(padraoId === v.id ? null : v.id)} aria-pressed={padraoId === v.id} aria-label={padraoId === v.id ? `Remover «${v.nome}» como padrão` : `Abrir «${v.nome}» por padrão`} title="Padrão">
            <Star className="ic" weight={padraoId === v.id ? "fill" : "regular"} />
          </button>
          {v.minha && (
            <button className="icon-btn" onClick={() => excluir(v)} aria-label={`Excluir «${v.nome}»`}>
              <Trash className="ic" />
            </button>
          )}
        </div>
      ))}
      <div className="vsep" />
      <form className="vnovo" onSubmit={(e) => { e.preventDefault(); void guardar(); }}>
        <input type="text" value={nome} onChange={(e) => setNome(e.target.value)} placeholder="Nome da visão" maxLength={60} aria-label="Nome da visão" data-testid="visao-nome" />
        {can("visoes.compartilhar") && (
          <label>
            <input type="checkbox" checked={equipe} onChange={(e) => setEquipe(e.target.checked)} />
            Compartilhar com a equipe
          </label>
        )}
        {erro && <div className="verro" role="alert">{erro}</div>}
        <button className="btn primary" type="submit" disabled={!nome.trim()} data-testid="visao-salvar">Salvar a visualização atual</button>
        {minha && <button className="btn" type="button" onClick={() => guardar(minha.id)}>Atualizar «{minha.nome}»</button>}
      </form>
    </div>
  );
}
