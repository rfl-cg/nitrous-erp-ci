import { msgErroSimples, errosDeCampos } from "../../lib/erro";
import { acaoConflitoDeEdicao, useEditorVersionado } from "../../lib/versao-edicao";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { PencilSimple, Plus, Trash, X } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, useCan } from "../../lib/session";
import { Field, Input, Modal, Select, useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroOpcoes } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { BuscaItem } from "../estoque/comum";
import { CelulaProduto } from "../../ui/LinhaProduto";
import { ETAPA, type Etapa } from "./comum";
import "./vendas.css";
import { useLojas } from "../../lib/listas-apoio";

type Modelo = Schemas["ModeloPedido"];
type Edit = Schemas["ModeloPedidoInput"] & { id?: string };

const chaveModelos = (etapa?: Etapa, todas = false) => ["modelos-pedido", etapa ?? "", todas] as const;
const SITUACAO: Record<string, string> = { inativo: "Item inativo", removido: "Item removido" };

const paraEditor = (m: Modelo): Edit => ({
  id: m.id,
  versao: m.atualizado_em,
  etapa: m.etapa,
  nome: m.nome,
  loja_id: m.loja_id ?? undefined,
  observacoes: m.observacoes,
  observacoes_internas: m.observacoes_internas,
  itens: m.itens.map((i) => ({ item_id: i.item_id, quantidade: i.quantidade, desconto: i.desconto === "0.00" ? "" : i.desconto, desconto_tipo: i.desconto_tipo, detalhes: i.detalhes })),
});

/** Aba «Modelos» de Vendas › Configurações de vendas: itens e observações salvos para começar um orçamento ou uma venda já preenchidos. */
export function ModelosPedido() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const lojas = useLojas();
  const lista = useQuery({ queryKey: chaveModelos(undefined, true), queryFn: () => api.call(api.client.GET("/modelos-pedido", { params: { query: { todas: true } } })) });
  const { edit, setEdit, alterar } = useEditorVersionado<Edit, Modelo>(lista.data, paraEditor);
  // nome, foto e situação dos itens do modelo aberto: o editor só guarda o item_id
  const [rotulos, setRotulos] = useState<Record<string, { nome: string; codigo: string; foto_id?: string | null; situacao?: string }>>({});
  const [erros, setErros] = useState<Record<string, string>>({});
  const abrir = (m?: Modelo) => {
    setErros({});
    setRotulos(Object.fromEntries((m?.itens ?? []).map((i) => [i.item_id, { nome: i.nome, codigo: i.codigo, foto_id: i.foto_id, situacao: i.situacao }])));
    setEdit(m ? paraEditor(m) : { etapa: "orcamento", nome: "", observacoes: "", observacoes_internas: "", itens: [] });
  };
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const { id, ...body } = edit;
    try {
      if (id) await api.call(api.client.PUT("/modelos-pedido/{id}", { params: { path: { id } }, body }));
      else await api.call(api.client.POST("/modelos-pedido", { body }));
      qc.invalidateQueries({ queryKey: ["modelos-pedido"] });
      toast("Modelo salvo");
      setEdit(null);
    } catch (e) {
      if (!(e instanceof ApiError)) return;
      const acao = acaoConflitoDeEdicao(e);
      if (acao) toast(e.message, "erro", acao);
      else setErros(errosDeCampos(e, "nome"));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  const excluir = async (m: Modelo) => {
    if (!(await confirm(`Excluir o modelo ${m.nome}?`, "Os pedidos já criados a partir dele não são alterados.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/modelos-pedido/{id}", { params: { path: { id: m.id } } }));
      qc.invalidateQueries({ queryKey: ["modelos-pedido"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const nomeLoja = (id?: string | null) => (id ? (lojas.data?.find((l) => l.id === id)?.nome ?? "Outra loja") : "Todas as lojas");
  const itens = edit?.itens ?? [];
  const setItem = (i: number, patch: Partial<Edit["itens"][number]>) => edit && alterar({ ...edit, itens: itens.map((x, j) => (j === i ? { ...x, ...patch } : x)) });
  return (
    <div className="fsec" data-testid="modelos-pedido">
      <header>
        <h2>Modelos de orçamento e de venda</h2>
        <p>Itens e observações recorrentes. Ao iniciar um orçamento ou uma venda, selecione o modelo para preencher o formulário. O modelo não armazena preço: aplica-se o da tabela no momento.</p>
        {(can("vendas.modelos.criar") || can("vendas.auxiliares.criar")) && (
          <button className="btn hbtn" onClick={() => abrir()} data-testid="novo-modelo">
            <Plus className="ic" />
            Novo modelo
          </button>
        )}
      </header>
      <CorpoDaLista
        q={lista}
        oque="os modelos"
        vazio={(lista.data ?? []).length === 0 ? <div className="empty" style={{ padding: 14 }}>Nenhum modelo ainda.</div> : null}
      >
        <TabelaResponsiva rotulo="Modelos de orçamento e de venda" semEnvoltorioDesktop className="table-wrap">
          <table>
            <tbody>
              {(lista.data ?? []).map((m) => (
                <tr key={m.id} data-testid="linha-modelo">
                  <td>
                    {m.nome}
                    <small className="hint" style={{ display: "block" }}>
                      {ETAPA[m.etapa].Nome} · {m.itens.length} {m.itens.length === 1 ? "item" : "itens"} · {nomeLoja(m.loja_id)}
                    </small>
                  </td>
                  <td className="r">
                    {(can("vendas.modelos.editar") || can("vendas.auxiliares.editar")) && (
                      <button className="icon-btn" aria-label={`Editar ${m.nome}`} onClick={() => abrir(m)}>
                        <PencilSimple className="ic" />
                      </button>
                    )}
                    {(can("vendas.modelos.excluir") || can("vendas.auxiliares.excluir")) && (
                      <button className="icon-btn rm" aria-label={`Excluir ${m.nome}`} onClick={() => excluir(m)}>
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
        title={edit?.id ? "Modelo de pedido" : "Novo modelo de pedido"}
        wide
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-modelo">
              Salvar
            </button>
          </>
        }
      >
        {edit && (
          <>
            <ErroOpcoes q={lojas} oque={OQUE.lojas} />
            <div className="fgrid" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))" }}>
              <Field label="Nome" req error={erros.nome}>
                <Input autoFocus value={edit.nome} onChange={(e) => alterar({ ...edit, nome: e.target.value })} aria-label="Nome do modelo" />
              </Field>
              <Field label="Aplica-se a" error={erros.etapa}>
                <Select
                  value={edit.etapa}
                  disabled={!!edit.id}
                  onChange={(e) => alterar({ ...edit, etapa: e.target.value === "venda" ? "venda" : "orcamento" })}
                  aria-label="Aplica-se a"
                  options={[
                    { value: "orcamento", label: "Orçamento" },
                    { value: "venda", label: "Venda" },
                  ]}
                />
              </Field>
              <Field label="Loja" hint="Vazio = todas as lojas" error={erros.loja_id}>
                <Select value={edit.loja_id ?? ""} onChange={(e) => alterar({ ...edit, loja_id: e.target.value || undefined })} aria-label="Loja" placeholder="Todas as lojas" options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} />
              </Field>
            </div>
            <div className="f" style={{ marginTop: 12 }}>
              <span>Itens do modelo</span>
              <div className="modelo-linhas" data-testid="modelo-itens">
                {itens.map((it, i) => (
                  <div className="modelo-linha" key={it.item_id} data-testid="modelo-item">
                    <div className="mn">
                      <CelulaProduto foto={rotulos[it.item_id]?.foto_id}>
                        <b>{rotulos[it.item_id]?.nome ?? it.item_id}</b>
                        <small>
                          {rotulos[it.item_id]?.codigo}
                          {rotulos[it.item_id]?.situacao && rotulos[it.item_id]?.situacao !== "ok" && ` · ${SITUACAO[rotulos[it.item_id]!.situacao!]}`}
                        </small>
                      </CelulaProduto>
                    </div>
                    <label>
                      <span>Qtd.</span>
                      <input className="num" inputMode="decimal" value={it.quantidade} onChange={(e) => setItem(i, { quantidade: e.target.value })} aria-label={`Quantidade de ${rotulos[it.item_id]?.nome ?? "item"}`} />
                    </label>
                    <label>
                      <span>Desconto</span>
                      <input className="num" inputMode="decimal" value={it.desconto ?? ""} onChange={(e) => setItem(i, { desconto: e.target.value })} aria-label={`Desconto de ${rotulos[it.item_id]?.nome ?? "item"}`} />
                    </label>
                    <label>
                      <span>Tipo</span>
                      <select value={it.desconto_tipo || "percentual"} onChange={(e) => setItem(i, { desconto_tipo: e.target.value === "valor" ? "valor" : "percentual" })} aria-label="Tipo do desconto">
                        <option value="percentual">%</option>
                        <option value="valor">R$</option>
                      </select>
                    </label>
                    <button className="icon-btn rm" aria-label={`Remover ${rotulos[it.item_id]?.nome ?? "item"}`} onClick={() => edit && alterar({ ...edit, itens: itens.filter((_, j) => j !== i) })}>
                      <X className="ic" />
                    </button>
                  </div>
                ))}
              </div>
              <BuscaItem
                uso="venda"
                placeholder="Buscar produto ou serviço para o modelo"
                onPick={(s) => {
                  setRotulos((r) => ({ ...r, [s.id]: { nome: s.nome, codigo: s.codigo, foto_id: s.foto_id } }));
                  if (itens.some((x) => x.item_id === s.id)) return;
                  alterar({ ...edit, itens: [...itens, { item_id: s.id, quantidade: "1", desconto: "", desconto_tipo: "percentual" }] });
                }}
              />
              {erros.itens && <small className="err">{erros.itens}</small>}
              {Object.entries(erros)
                .filter(([k]) => k.startsWith("itens."))
                .map(([k, v]) => (
                  <small className="err" key={k}>
                    {v}
                  </small>
                ))}
            </div>
            <div className="fgrid" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(260px, 1fr))", marginTop: 12 }}>
              <Field label="Observações" hint="Saem na impressão e na página do cliente">
                <textarea rows={3} value={edit.observacoes ?? ""} onChange={(e) => alterar({ ...edit, observacoes: e.target.value })} aria-label="Observações do modelo" />
              </Field>
              <Field label="Observações internas" hint="Uso interno, não saem na impressão">
                <textarea rows={3} value={edit.observacoes_internas ?? ""} onChange={(e) => alterar({ ...edit, observacoes_internas: e.target.value })} aria-label="Observações internas do modelo" />
              </Field>
            </div>
          </>
        )}
      </Modal>
      {node}
    </div>
  );
}

/** «Começar de um modelo» do formulário de orçamento e de venda: lista os modelos da etapa e entrega o escolhido a quem preenche o formulário. */
export function ComecarDeModelo({ etapa, onPick }: { etapa: Etapa; onPick: (id: string) => Promise<void> }) {
  const [ocupado, setOcupado] = useState(false);
  const lista = useQuery({ queryKey: chaveModelos(etapa), queryFn: () => api.call(api.client.GET("/modelos-pedido", { params: { query: { etapa } } })), staleTime: 30_000, retry: false });
  // UX-24: sem a lista, quem tem modelo acharia que não tem; o aviso diz que a leitura falhou (some sem modelo e sem permissão, como antes)
  if (!lista.data?.length) return <ErroOpcoes q={lista} oque="os modelos" />;
  return (
    <section className="fsec reveal" id="p-modelo" data-testid="comecar-de-modelo">
      <header>
        <h2>Iniciar a partir de um modelo</h2>
        <p>Preenche os itens e as observações salvos. O preço é o da tabela atual, e tudo pode ser alterado.</p>
      </header>
      <div className="addrow">
        <Select
          value=""
          disabled={ocupado}
          aria-label="Iniciar a partir de um modelo"
          placeholder="Selecione um modelo"
          options={lista.data.map((m) => ({ value: m.id, label: `${m.nome} (${m.itens.length} ${m.itens.length === 1 ? "item" : "itens"})` }))}
          onChange={async (e) => {
            const id = e.target.value;
            if (!id) return;
            setOcupado(true);
            try {
              await onPick(id);
            } finally {
              setOcupado(false);
            }
          }}
        />
      </div>
    </section>
  );
}
