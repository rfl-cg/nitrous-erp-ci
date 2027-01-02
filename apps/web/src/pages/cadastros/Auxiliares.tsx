import { msgErro, errosDeCampos } from "../../lib/erro";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { acaoConflitoDeEdicao, useEditorVersionado, acaoDoConflito, registroAtualizado } from "../../lib/versao-edicao";
import { api, useCan } from "../../lib/session";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, Tabs, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { useAvisarFalha } from "../../ui/useAvisarFalha";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { CadastrosTabs } from "./comum";

type Aba = "tipos-contato" | "tipos-endereco" | "campos-extras";

export function Auxiliares() {
  const [aba, setAba] = useState<Aba>("tipos-contato");
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Cadastros</div>
          <h1>Tipos e campos extras</h1>
        </div>
      </div>
      <CadastrosTabs />
      <div className="aux-layout">
        <Tabs
          className="vertical"
          value={aba}
          onChange={setAba}
          items={[
            { value: "tipos-contato", label: "Tipos de contato" },
            { value: "tipos-endereco", label: "Tipos de endereço" },
            { value: "campos-extras", label: "Campos extras" },
          ]}
        />
        <div>{aba === "campos-extras" ? <CamposExtras /> : <TiposAux key={aba} path={aba} />}</div>
      </div>
    </>
  );
}

function tipoParaEditor(tipo: Schemas["TipoAux"]): Schemas["TipoAuxInput"] & { id?: string } {
  return { id: tipo.id, nome: tipo.nome, versao: tipo.atualizado_em };
}

function TiposAux({ path }: { path: "tipos-contato" | "tipos-endereco" }) {
  const qc = useQueryClient();
  const toast = useToast();
  const can = useCan();
  const { confirm, node } = useConfirm();
  const [erro, setErro] = useState("");
  const lista = useQuery({ queryKey: [path], queryFn: () => api.call(api.client.GET(`/${path}` as "/tipos-contato")) });
  const { edit, setEdit, alterar } = useEditorVersionado(lista.data, tipoParaEditor);
  const titulo = path === "tipos-contato" ? "Tipos de contato" : "Tipos de endereço";
  const salvar = async () => {
    setErro("");
    try {
      if (edit?.id) await api.call(api.client.PUT(`/${path}/{id}` as "/tipos-contato/{id}", { params: { path: { id: edit.id } }, body: { nome: edit.nome, versao: edit.versao } }));
      else await api.call(api.client.POST(`/${path}` as "/tipos-contato", { body: { nome: edit!.nome } }));
      qc.invalidateQueries({ queryKey: [path] });
      toast("Salvo");
      setEdit(null);
    } catch (e) {
      const acao = acaoDoConflito(e, async () => {
        const registro = await registroAtualizado(lista, edit?.id);
        if (registro === undefined) return;
        setEdit(registro ? tipoParaEditor(registro) : null);
        setErro("");
      });
      if (e instanceof ApiError && acao) toast(e.message, "erro", acao);
      else setErro(msgErro(e, "Não foi possível salvar."));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  const avisarFalha = useAvisarFalha(); // ROB-86: a API recusar a exclusão avisa em vez de a linha ficar como estava, sem dizer nada
  const excluir = avisarFalha(async (t: Schemas["TipoAux"]) => {
    if (!(await confirm(`Excluir “${t.nome}”?`, "Os cadastros que usam este tipo ficam sem tipo.", "Excluir", true))) return;
    await api.call(api.client.DELETE(`/${path}/{id}` as "/tipos-contato/{id}", { params: { path: { id: t.id } } }));
    qc.invalidateQueries({ queryKey: [path] });
  }, "Não foi possível excluir o tipo.");
  return (
    <div className="fsec">
      <header>
        <h2>{titulo}</h2>
        <p>Usados no cadastro de clientes, fornecedores e transportadoras.</p>
        {can("cadastros.auxiliares.criar") && (
          <button className="btn hbtn" onClick={() => setEdit({ nome: "" })}>
            <Plus className="ic" />
            {path === "tipos-contato" ? "Novo tipo de contato" : "Novo tipo de endereço"}
          </button>
        )}
      </header>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque={titulo.toLowerCase()}
        vazio={(lista.data ?? []).length === 0 ? <Empty title="Nenhum tipo cadastrado" /> : null}
      >
        <ul className="aux-list">
          {(lista.data ?? []).map((t) => (
            <li key={t.id}>
              <span>{t.nome}</span>
              {can("cadastros.auxiliares.editar") && (
                <button className="icon-btn" aria-label={`Renomear ${t.nome}`} onClick={() => setEdit(tipoParaEditor(t))}>
                  <PencilSimple className="ic" />
                </button>
              )}
              {can("cadastros.auxiliares.excluir") && (
                <button
                  className="icon-btn rm"
                  aria-label={`Excluir ${t.nome}`}
                  onClick={() => excluir(t)}
                >
                  <Trash className="ic" />
                </button>
              )}
            </li>
          ))}
        </ul>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={edit?.id ? "Renomear" : `Novo ${path === "tipos-contato" ? "tipo de contato" : "tipo de endereço"}`}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>
              Salvar
            </button>
          </>
        }
      >
        <form onSubmit={(e) => (e.preventDefault(), executar())}>
          <Field label="Nome" error={erro}>
            <Input autoFocus value={edit?.nome} onChange={(e) => alterar({ ...edit!, nome: e.target.value })} placeholder={path === "tipos-contato" ? "Telegram" : "Depósito"} />
          </Field>
        </form>
      </Modal>
      {node}
    </div>
  );
}

const ENT_CADASTROS: Record<string, string> = { cliente: "Clientes", fornecedor: "Fornecedores", funcionario: "Funcionários" };
const TIPOS: Record<string, string> = { texto: "Texto", numero: "Número", data: "Data", lista: "Lista de opções" };
const TIPOS_COMPLETO: Record<string, string> = { ...TIPOS, lista: "Seleção única", multipla: "Múltipla seleção", cpf: "CPF", cnpj: "CNPJ" };
const FILTRAVEIS = new Set(["cliente", "oportunidade", "prospeccao"]); // entidades cujas listas filtram por campo (CRM-G15)
const IMPRESSAO: Record<string, string> = { preenchido: "Quando preenchido", sempre: "Sempre exibir", nunca: "Nunca exibir" };

function campoParaEditor(campo: Schemas["CampoExtra"]): Schemas["CampoExtraInput"] & { id?: string; opcoesTxt: string } {
  const { atualizado_em, ...dados } = campo;
  return { ...dados, versao: atualizado_em, opcoesTxt: campo.opcoes.join(", ") };
}

/** Editor de campos extras. Cadastros e Itens usam o mesmo, cada um com suas entidades e permissões. */
export function CamposExtras({ ENT = ENT_CADASTROS, perm = "cadastros.auxiliares", texto = "Campos exclusivos da sua empresa. Aparecem no formulário do cadastro selecionado.", exemplo = "Ex.: Ramo de atividade, Data da última visita, Código no sistema antigo.", completo = false, permUnica }: { ENT?: Record<string, string>; perm?: string; texto?: string; exemplo?: string; completo?: boolean; permUnica?: string }) {
  const comSimNao = Object.keys(ENT).some((e) => FILTRAVEIS.has(e)); // as telas de cliente e do CRM sabem responder «sim ou não»
  const tipos: Record<string, string> = { ...(completo ? TIPOS_COMPLETO : TIPOS), ...(comSimNao ? { sim_nao: "Sim ou não" } : {}) };
  const pode = (acao: string) => can(permUnica ?? `${perm}.${acao}`);
  const comOpcoes = (t?: string) => t === "lista" || t === "multipla";
  const qc = useQueryClient();
  const toast = useToast();
  const can = useCan();
  const { confirm, node } = useConfirm();
  const [erros, setErros] = useState<Record<string, string>>({});
  const todos = useQuery({ queryKey: ["campos-extras"], queryFn: () => api.call(api.client.GET("/campos-extras")) });
  const lista = { ...todos, data: todos.data?.filter((c) => c.entidade in ENT) };
  const { edit, setEdit, alterar } = useEditorVersionado(lista.data, campoParaEditor);
  const primeira = Object.keys(ENT)[0] as Schemas["CampoExtraInput"]["entidade"];
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const body = { entidade: edit.entidade, nome: edit.nome, tipo: edit.tipo, obrigatorio: edit.obrigatorio, ...(FILTRAVEIS.has(edit.entidade) ? { filtravel: !!edit.filtravel } : {}), ...(completo ? { impressao: edit.impressao || "preenchido" } : {}), opcoes: comOpcoes(edit.tipo) ? edit.opcoesTxt.split(",").map((s) => s.trim()).filter(Boolean) : [] };
    try {
      if (edit.id) await api.call(api.client.PUT("/campos-extras/{id}", { params: { path: { id: edit.id } }, body: { ...body, versao: edit.versao } }));
      else await api.call(api.client.POST("/campos-extras", { body }));
      qc.invalidateQueries({ queryKey: ["campos-extras"] });
      toast("Campo salvo");
      setEdit(null);
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e, async () => {
          const registro = await registroAtualizado(todos, edit.id, (item) => item.entidade in ENT);
          if (registro === undefined) return;
          setEdit(registro ? campoParaEditor(registro) : null);
          setErros({});
        });
        if (acao) toast(e.message, "erro", acao);
        else setErros(errosDeCampos(e, "nome"));
      } else toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  const avisarFalha = useAvisarFalha(); // ROB-86: a API recusar a exclusão avisa em vez de a linha ficar como estava, sem dizer nada
  const excluir = avisarFalha(async (c: Schemas["CampoExtra"]) => {
    if (!(await confirm(`Excluir o campo “${c.nome}”?`, "Os valores já preenchidos deixam de aparecer.", "Excluir", true))) return;
    await api.call(api.client.DELETE("/campos-extras/{id}", { params: { path: { id: c.id } } }));
    qc.invalidateQueries({ queryKey: ["campos-extras"] });
  }, "Não foi possível excluir o campo.");
  return (
    <div className="fsec">
      <header>
        <h2>Campos extras</h2>
        <p>{texto}</p>
        {pode("criar") && (
          <button className="btn hbtn" onClick={() => setEdit({ entidade: primeira, nome: "", tipo: "texto", obrigatorio: false, opcoesTxt: "" })}>
            <Plus className="ic" />
            Novo campo
          </button>
        )}
      </header>
      <AvisoAtualizar q={todos} />
      {lista.isLoading ? (
        <Spinner />
      ) : estadoDaLista(todos, false) === "erro" ? (
        <ErroCarregar q={todos} oque="os campos extras" />
      ) : (lista.data ?? []).length === 0 ? (
        <Empty title="Nenhum campo extra" text={exemplo} />
      ) : (
        <TabelaResponsiva rotulo="Campos extras" semEnvoltorioDesktop className="table-wrap"><table>
          <thead>
            <tr>
              <th>Nome</th>
              <th>Cadastro</th>
              <th>Tipo</th>
              <th>Obrigatório</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {(lista.data ?? []).map((c) => (
              <tr key={c.id}>
                <td>{c.nome}</td>
                <td className="muted">{ENT[c.entidade] ?? c.entidade}</td>
                <td className="muted">
                  {tipos[c.tipo] ?? c.tipo}
                  {comOpcoes(c.tipo) && <small className="muted"> · {c.opcoes.join(", ")}</small>}
                </td>
                <td className="muted">{c.obrigatorio ? "Sim" : "Não"}</td>
                <td className="r">
                  {pode("editar") && (
                    <button className="icon-btn" aria-label="Editar" onClick={() => setEdit(campoParaEditor(c))}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {pode("excluir") && (
                    <button
                      className="icon-btn rm"
                      aria-label="Excluir"
                      onClick={() => excluir(c)}
                    >
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      )}
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar campo extra" : "Novo campo extra"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>
              Salvar campo
            </button>
          </>
        }
      >
        {edit && (
          <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
            <Field label="Nome" req error={erros.nome}>
              <Input autoFocus value={edit.nome} onChange={(e) => alterar({ ...edit, nome: e.target.value })} />
            </Field>
            <Field label="Cadastro">
              <Select value={edit.entidade} onChange={(e) => alterar({ ...edit, entidade: e.target.value as never })} options={Object.entries(ENT).map(([value, label]) => ({ value, label }))} />
            </Field>
            <Field label="Tipo">
              <Select value={edit.tipo} onChange={(e) => alterar({ ...edit, tipo: e.target.value as never })} options={Object.entries(tipos).map(([value, label]) => ({ value, label }))} />
            </Field>
            <div className="f">
              <span>Obrigatório</span>
              <Switch checked={!!edit.obrigatorio} onChange={(v) => alterar({ ...edit, obrigatorio: v })} label="Obrigatório" />
            </div>
            {FILTRAVEIS.has(edit.entidade) && (
              <div className="f">
                <span>Usar como filtro</span>
                <Switch checked={!!edit.filtravel} onChange={(v) => alterar({ ...edit, filtravel: v })} label="Usar como filtro nas listas" />
              </div>
            )}
            {completo && (
              <Field label="Exibir na impressão">
                <Select value={edit.impressao || "preenchido"} onChange={(e) => alterar({ ...edit, impressao: e.target.value as never })} options={Object.entries(IMPRESSAO).map(([value, label]) => ({ value, label }))} />
              </Field>
            )}
            {comOpcoes(edit.tipo) && (
              <Field label="Opções" span={2} error={erros.opcoes} hint="Separe por vírgula. Ex.: Mercado, Padaria, Restaurante">
                <Input value={edit.opcoesTxt} onChange={(e) => alterar({ ...edit, opcoesTxt: e.target.value })} />
              </Field>
            )}
          </div>
        )}
      </Modal>
      {node}
    </div>
  );
}
