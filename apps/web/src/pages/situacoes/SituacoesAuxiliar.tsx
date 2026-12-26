// DUP-225: a tela «Situações» (Vendas, Estoque e Financeiro) morava em três cópias. Aqui ficam a casca comum: cabeçalho, tabela
// arrastável (`useOrdem`), editar/excluir com confirmação, modal com o salvar de clique único, conflito de edição, erros de campo e
// a lista de grupos bloqueados. Cada módulo entrega um `ModuloSituacoes` (endpoints, colunas, automações, textos, `data-testid`).
// O cliente da API é tipado por caminho, então os endpoints entram como callbacks (`ordenar`, `criar`, `atualizar`, `excluir`).
import { ApiError } from "@nitrous/api-client";
import type { UseQueryResult } from "@tanstack/react-query";
import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState, type ReactNode } from "react";
import { msgErro, msgErroSimples, errosDeCampos } from "../../lib/erro";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { api, useCan } from "../../lib/session";
import { acaoConflitoDeEdicao, precondicaoDaColecao, registroAtualizado, useEditorVersionado } from "../../lib/versao-edicao";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroOpcoes } from "../../ui/ErroCarregar";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Field, Input, Modal, Switch, ThAcoes, useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { useOrdem } from "../../ui/useOrdem";
import { CORES, SituacaoSelo } from "../estoque/comum";
import { radiosTeclado } from "../../ui/useAbasTeclado";

/** O que a tabela lê de uma situação (as três respostas da API trazem estes campos). */
export type SituacaoLinha = { id: string; nome: string; cor: string; atualizado_em: string; ordem: number; permite_edicao: boolean; exibir_listagem: boolean };
/** O que o modal edita (o `SitEdit` de cada módulo: o corpo da API mais o `id` da situação em edição). */
export type SituacaoEdicao = { id?: string; nome: string; cor: string; grupos_bloqueados?: string[] };
/** O corpo do PUT de ordem: os ids na nova ordem mais a precondição de versão da coleção. */
export type CorpoOrdem = { ids: string[] } & ReturnType<typeof precondicaoDaColecao>;

/** O que o `corpo` do modal recebe da casca. */
export type ContextoSituacao<E extends SituacaoEdicao> = {
  edit: E;
  alterar: (edicao: E) => void;
  erros: Record<string, string>;
  grupos: UseQueryResult<{ id: string; nome: string }[]>;
  podeGrupos: boolean;
};

export type ColunaSituacao<T> = { cab: string; cel: (s: T) => ReactNode; classe?: (s: T) => string };

export type ModuloSituacoes<T extends SituacaoLinha, E extends SituacaoEdicao> = {
  /** Prefixo das permissões: `<permissao>.criar|editar|excluir`. */
  permissao: string;
  lista: UseQueryResult<T[]>;
  /** Chave exata da lista aberta (a ordem grava nela); `chaveInvalidar` (padrão: a mesma) é a que um salvar/excluir refaz. */
  chaveConsulta: readonly unknown[];
  chaveInvalidar?: readonly unknown[];
  /** Precisa ser estável (função do módulo, não criada a cada render): `useEditorVersionado` a observa. */
  paraEditor: (s: T) => E;
  nova: () => E;
  ordenar: (corpo: CorpoOrdem) => Promise<unknown>;
  criar: (corpo: Omit<E, "id">) => Promise<unknown>;
  atualizar: (id: string, corpo: Omit<E, "id">) => Promise<unknown>;
  excluir: (s: T) => Promise<unknown>;
  cabecalho: { titulo: string; texto: string; testidNova: string };
  /** O que fica entre o cabeçalho e a lista (o seletor de etapa de Vendas). */
  acima?: ReactNode;
  /** Colunas entre «Nome» e «Listagem». */
  colunas: ColunaSituacao<T>[];
  tabelaClasse?: string;
  /** Com `classe`, os botões Subir/Descer do toque saem dentro de um `<div className>` (UX-42). */
  classeOrdem?: string;
  /** O selo «Padrão» ao lado do nome (Vendas e Estoque: a situação padrão; Financeiro: a de fábrica). */
  etiquetaPadrao: (s: T) => boolean;
  podeExcluir?: (s: T) => boolean;
  confirmarExclusao: (s: T) => { titulo: string; texto: string };
  modal: { titulo: (edit: E) => string; largo?: boolean; salvar: (edit: E) => string; testidSalvar?: string };
  /** O conteúdo do modal, montado com `CampoNome`, `CampoCor`, `CampoSwitch` e `GruposBloqueados`. */
  corpo: (contexto: ContextoSituacao<E>) => ReactNode;
};

export function SituacoesAuxiliar<T extends SituacaoLinha, E extends SituacaoEdicao>({ m }: { m: ModuloSituacoes<T, E> }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const { lista } = m;
  // erro-silencioso: o erro das opções sai no ErroOpcoes de GruposBloqueados (abaixo, neste arquivo)
  const grupos = useQuery({ queryKey: ["grupos-acesso"], queryFn: () => api.call(api.client.GET("/grupos-acesso")), enabled: can("config.grupos") });
  const { edit, setEdit, alterar } = useEditorVersionado(lista.data, m.paraEditor);
  const [erros, setErros] = useState<Record<string, string>>({});
  // O modal anima a saída com o último conteúdo: sem guardar o último `edit`, o título e o botão esvaziam no meio do fade.
  const ultimoEdit = useRef(edit);
  if (edit) ultimoEdit.current = edit;
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const invalidar = () => qc.invalidateQueries({ queryKey: m.chaveInvalidar ?? m.chaveConsulta });
  const { itens, props, controles } = useOrdem(
    lista.data,
    async (ids) => {
      const atual = await m.ordenar({ ids, ...precondicaoDaColecao(lista.data) });
      qc.setQueryData(m.chaveConsulta, atual);
    },
    can(`${m.permissao}.editar`),
  );
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const { id, ...corpo } = edit;
    try {
      if (id) await m.atualizar(id, corpo);
      else await m.criar(corpo);
      invalidar();
      toast("Situação salva");
      setEdit(null);
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e, async () => {
          const registro = await registroAtualizado(lista, id);
          if (registro === undefined) return;
          setEdit(registro ? m.paraEditor(registro) : null);
          setErros({});
        });
        if (acao) toast(e.message, "erro", acao);
        else {
          setErros(errosDeCampos(e, "nome"));
          irParaErro();
        }
      } else toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  const excluir = async (s: T) => {
    const { titulo, texto } = m.confirmarExclusao(s);
    if (!(await confirm(titulo, texto, "Excluir", true))) return;
    try {
      await m.excluir(s);
      invalidar();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  return (
    <div className="fsec">
      <header>
        <h2>{m.cabecalho.titulo}</h2>
        <p>{m.cabecalho.texto}</p>
        {can(`${m.permissao}.criar`) && (
          <button className="btn hbtn" onClick={() => setEdit(m.nova())} data-testid={m.cabecalho.testidNova}>
            <Plus className="ic" />
            Nova situação
          </button>
        )}
      </header>
      {m.acima}
      <AvisoAtualizar q={lista} />
      <CorpoDaLista q={lista} oque="as situações">
        <TabelaResponsiva rotulo={m.cabecalho.titulo} semEnvoltorioDesktop className={m.tabelaClasse}>
          <table>
            <thead>
              <tr>
                <ThAcoes style={{ width: 30 }} rotulo="Reordenar" />
                <th>Nome</th>
                {m.colunas.map((c) => (
                  <th key={c.cab}>{c.cab}</th>
                ))}
                <th>Listagem</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {itens.map((s) => (
                <tr key={s.id} {...props(s.id)}>
                  <td className="handle" aria-label="Arrastar">
                    {controles(s.id, s.nome, m.classeOrdem ? { classe: m.classeOrdem } : undefined)}
                  </td>
                  <td>
                    <SituacaoSelo s={s} />
                    {m.etiquetaPadrao(s) && <span className="pill-t">Padrão</span>}
                  </td>
                  {m.colunas.map((c) => (
                    <td key={c.cab} className={c.classe?.(s) || undefined}>
                      {c.cel(s)}
                    </td>
                  ))}
                  <td>{s.exibir_listagem ? "Exibe" : <span className="muted">Oculta</span>}</td>
                  <td className="r">
                    {can(`${m.permissao}.editar`) && (
                      <button className="icon-btn" aria-label={`Editar ${s.nome}`} onClick={() => setEdit(m.paraEditor(s))}>
                        <PencilSimple className="ic" />
                      </button>
                    )}
                    {can(`${m.permissao}.excluir`) && (m.podeExcluir?.(s) ?? true) && (
                      <button className="icon-btn rm" aria-label={`Excluir ${s.nome}`} onClick={() => excluir(s)}>
                        <Trash className="ic" />
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        wide={m.modal.largo}
        title={ultimoEdit.current ? m.modal.titulo(ultimoEdit.current) : ""}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid={m.modal.testidSalvar}>
              {ultimoEdit.current ? m.modal.salvar(ultimoEdit.current) : ""}
            </button>
          </>
        }
      >
        {edit && m.corpo({ edit, alterar, erros, grupos, podeGrupos: can("config.grupos") })}
      </Modal>
      {node}
    </div>
  );
}

/** A coluna «Edição» (permite ou trava a edição do documento); o Financeiro diz «Trava» onde os outros dizem «Travada». */
export const colunaEdicao = <T extends SituacaoLinha>(travada = "Travada"): ColunaSituacao<T> => ({
  cab: "Edição",
  cel: (s) => (s.permite_edicao ? "Permite" : <span className="muted">{travada}</span>),
});

/**
 * «Nome» do modal. `enxuto` é o formulário antigo do Financeiro (sem rótulo acessível nem foco automático); os demais são completos.
 * A diferença é só histórica (regra 11: a tela não muda); unificar fica para quando o Rafael pedir mudança visual.
 */
export function CampoNome<E extends SituacaoEdicao>({ edit, alterar, erros, hint, enxuto }: { edit: E; alterar: (e: E) => void; erros: Record<string, string>; hint?: string; enxuto?: boolean }) {
  return (
    <Field label="Nome" req span={enxuto ? 2 : undefined} error={erros.nome} hint={hint}>
      <Input autoFocus={!enxuto} value={edit.nome} onChange={(e) => alterar({ ...edit, nome: e.target.value })} aria-label={enxuto ? undefined : "Nome da situação"} />
    </Field>
  );
}

/** A paleta de cores. `enxuto`: como em `CampoNome`. */
export function CampoCor<E extends SituacaoEdicao>({ edit, alterar, enxuto }: { edit: E; alterar: (e: E) => void; enxuto?: boolean }) {
  const escolher = (v: string) => alterar({ ...edit, cor: v as E["cor"] });
  return (
    <div className={enxuto ? "f s2" : "f"}>
      <span>Cor</span>
      {enxuto ? (
        <div className="cores">
          {CORES.map((c) => (
            <button key={c.v} type="button" className={`cor ${edit.cor === c.v ? "on" : ""}`} style={{ background: c.c }} onClick={() => escolher(c.v)} aria-label={c.v} />
          ))}
        </div>
      ) : (
        <div className="cores" role="radiogroup" aria-label="Cor" {...radiosTeclado()}>
          {CORES.map((c) => (
            <button key={c.v} type="button" className={`cor ${edit.cor === c.v ? "on" : ""}`} style={{ background: c.c }} aria-label={c.v} aria-checked={edit.cor === c.v} role="radio" onClick={() => escolher(c.v)} />
          ))}
        </div>
      )}
    </div>
  );
}

/** Um interruptor do modal: título, `Switch` (com o `rotulo` acessível, padrão o próprio título), dica e erro. */
export function CampoSwitch({ titulo, rotulo, valor, aoMudar, hint, erro }: { titulo: string; rotulo?: string; valor: boolean; aoMudar: (v: boolean) => void; hint?: string; erro?: string }) {
  return (
    <div className="f">
      <span>{titulo}</span>
      <Switch checked={valor} onChange={aoMudar} label={rotulo ?? titulo} />
      {hint && <small className="hint">{hint}</small>}
      {erro && <small className="err">{erro}</small>}
    </div>
  );
}

/**
 * As caixas dos grupos de usuários que não podem trocar a situação (`grupos_bloqueados`). `comMoldura`: a caixa do Financeiro (com o
 * contorno da lista de opções e o erro de carregar antes dela); sem ela, a lista vem sem moldura, com o erro dentro.
 */
export function GruposBloqueados<E extends SituacaoEdicao>({ edit, alterar, grupos, comMoldura }: { edit: E; alterar: (e: E) => void; grupos: UseQueryResult<{ id: string; nome: string }[]>; comMoldura?: boolean }) {
  const bloqueados = edit.grupos_bloqueados ?? [];
  const caixas = (grupos.data ?? []).map((g) => (
    <label key={g.id}>
      <input type="checkbox" checked={bloqueados.includes(g.id)} onChange={(e) => alterar({ ...edit, grupos_bloqueados: e.target.checked ? [...bloqueados, g.id] : bloqueados.filter((x) => x !== g.id) })} />
      {g.nome}
    </label>
  ));
  if (comMoldura)
    return (
      <>
        <ErroOpcoes q={grupos} oque="os grupos de acesso" />
        <div className="toggles" style={{ margin: 0 }}>
          {caixas}
        </div>
      </>
    );
  return (
    <div className="toggles" style={{ margin: 0, padding: 0, border: 0 }}>
      <ErroOpcoes q={grupos} oque="os grupos de usuários" />
      {caixas}
    </div>
  );
}
