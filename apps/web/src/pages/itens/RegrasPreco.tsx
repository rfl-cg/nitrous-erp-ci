import { CelulaProduto } from "../../ui/LinhaProduto";
import { msgErroSimples, errosDeCampos, temErrosDeCampo } from "../../lib/erro";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { api, useCan } from "../../lib/session";
import { buscarClientesCadastro, RECENTES_CLIENTE } from "../../lib/listas-apoio";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Field, Input, Modal, Select, Switch, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroOpcoes } from "../../ui/ErroCarregar";
import { BuscaItem } from "../estoque/comum";
import { BuscaSelect, quantidadeEditavel, useGrupos } from "./comum";
import { OQUE } from "../../lib/nomes-apoio";
import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { apiNum, n2, qtd } from "../../lib/numeros";
import { fmtDiaISO as dia } from "../../lib/datas";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { PessoaSugerida } from "../../ui/Sugestao";
import { SelectBusca } from "../../ui/SelectBusca";

// OE-24: regras de preço de uma tabela (vigência, quantidade mínima, alcance e prioridade).
type Regra = Schemas["RegraPreco"];
type Form = Schemas["RegraPrecoInput"] & { id?: string; itemNome?: string; itemFoto?: string | null; clienteNome?: string };

const ESCOPOS = [
  { value: "item", label: "Um item (ou variação exata)" },
  { value: "variacao", label: "Todas as variações de um produto" },
  { value: "categoria", label: "Uma categoria (grupo de produtos)" },
  { value: "marca", label: "Uma marca" },
  { value: "geral", label: "Todos os itens da tabela" },
];


function alvo(r: Regra) {
  if (r.escopo === "item") return r.item_nome ?? "";
  if (r.escopo === "variacao") return `Variações de ${r.item_nome ?? ""}`;
  if (r.escopo === "categoria") return `Categoria: ${r.grupo_nome ?? ""}`;
  if (r.escopo === "marca") return `Marca: ${r.marca ?? ""}`;
  return "Todos os itens";
}

const textoRegra = (r: Regra) => (
  <>
    {alvo(r)}
    {r.cliente_nome && <small className="muted"> · só {r.cliente_nome}</small>}
    {!r.ativo && <span className="status s-draft"> Inativa</span>}
  </>
);

function preco(r: Regra) {
  const v = Number(r.valor);
  return r.tipo_ajuste === "valor" ? `R$ ${n2(r.valor)}` : `${v > 0 ? "+" : ""}${n2(r.valor)}% sobre a tabela`;
}

export function RegrasPreco({ tabela, onClose }: { tabela: Schemas["TabelaPreco"] | null; onClose: () => void }) {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const grupos = useGrupos();
  const [form, setForm] = useState<Form | null>(null);
  const [versao, setVersao] = useState<string | undefined>();
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const lista = useQuery({
    queryKey: ["tabelas-preco", "regras", tabela?.id],
    enabled: !!tabela,
    queryFn: () => api.call(api.client.GET("/tabelas-preco/{id}/regras", { params: { path: { id: tabela!.id } } })),
  });
  const editar = can("itens.auxiliares.editar") && !!tabela?.pode_alterar;
  const novo = () => (setErros({}), setVersao(undefined), setForm({ escopo: "geral", tipo_ajuste: "valor", valor: "", qtd_minima: "", prioridade: 0, ativo: true }));
  const abrir = (r: Regra) => {
    setErros({});
    setVersao(r.atualizado_em);
    setForm({ id: r.id, escopo: r.escopo, item_id: r.item_id, itemNome: r.item_nome, itemFoto: r.foto_id, grupo_id: r.grupo_id, marca: r.marca, cliente_id: r.cliente_id, clienteNome: r.cliente_nome, qtd_minima: Number(r.qtd_minima) ? quantidadeEditavel(r.qtd_minima) : "", inicio: r.inicio, fim: r.fim, prioridade: r.prioridade, tipo_ajuste: r.tipo_ajuste, valor: r.valor, ativo: r.ativo });
  };
  const salvar = async () => {
    if (!form || !tabela) return;
    const { id, itemNome: _i, itemFoto: _f, clienteNome: _c, ...resto } = form;
    const body: Schemas["RegraPrecoInput"] = { ...resto, valor: apiNum(String(form.valor)), qtd_minima: form.qtd_minima ? apiNum(form.qtd_minima) : undefined, inicio: form.inicio || undefined, fim: form.fim || undefined, versao };
    try {
      await api.call(id ? api.client.PUT("/tabelas-preco/{id}/regras/{regra_id}", { params: { path: { id: tabela.id, regra_id: id } }, body }) : api.client.POST("/tabelas-preco/{id}/regras", { params: { path: { id: tabela.id } }, body }));
      qc.invalidateQueries({ queryKey: ["tabelas-preco", "regras", tabela.id] });
      toast("Regra salva");
      setForm(null);
    } catch (e) {
      if (e instanceof ApiError) {
        setErros(errosDeCampos(e));
        if (!temErrosDeCampo(e)) toast(e.message, "erro");
        else irParaErro();
      } else toast("Não foi possível salvar.", "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  const excluir = async (r: Regra) => {
    if (!tabela || !(await confirm("Excluir a regra?", "Pedidos já registrados não são alterados.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/tabelas-preco/{id}/regras/{regra_id}", { params: { path: { id: tabela.id, regra_id: r.id } } }));
      qc.invalidateQueries({ queryKey: ["tabelas-preco", "regras", tabela.id] });
      toast("Regra excluída");
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
    }
  };
  const alvoCampo = () => {
    if (!form) return null;
    if (form.escopo === "item" || form.escopo === "variacao")
      return (
        <Field como="div" label={form.escopo === "item" ? "Item" : "Produto com variações"} req error={erros.item_id} span={2}>
          {form.item_id ? (
            <div className="inline-pick">
              <CelulaProduto foto={form.itemFoto}>{form.itemNome}</CelulaProduto>
              <button type="button" className="btn sm" onClick={() => setForm({ ...form, item_id: undefined, itemNome: undefined })}>Alterar</button>
            </div>
          ) : (
            <BuscaItem uso="venda" placeholder="Buscar produto por nome ou código" onPick={(s) => setForm({ ...form, item_id: s.id, itemNome: s.nome, itemFoto: s.foto_id })} />
          )}
        </Field>
      );
    if (form.escopo === "categoria")
      return (
        <Field label="Categoria" req error={erros.grupo_id}>
          <SelectBusca value={form.grupo_id ?? ""} placeholder="Selecione" onChange={(e) => setForm({ ...form, grupo_id: e.target.value || undefined })} options={(grupos.data ?? []).map((g) => ({ value: g.id, label: g.nome }))} />
          <ErroOpcoes q={grupos} oque={OQUE.grupos} />
        </Field>
      );
    if (form.escopo === "marca")
      return (
        <Field label="Marca" req error={erros.marca} hint="Vale o campo extra «Marca» do produto">
          <Input value={form.marca ?? ""} onChange={(e) => setForm({ ...form, marca: e.target.value })} />
        </Field>
      );
    return null;
  };
  return (
    <Modal
      open={!!tabela}
      onClose={onClose}
      wide
      title={`Regras de preço · ${tabela?.nome ?? ""}`}
      footer={
        form ? (
          <>
            <button className="btn ghost" onClick={() => setForm(null)}>Voltar</button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>Salvar regra</button>
          </>
        ) : (
          <button className="btn ghost" onClick={onClose}>Fechar</button>
        )
      }
    >
      {node}
      {form ? (
        <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
          <Field label="Vale para" req error={erros.escopo}>
            <Select value={form.escopo} onChange={(e) => setForm({ ...form, escopo: e.target.value as Form["escopo"], item_id: undefined, itemNome: undefined, grupo_id: undefined, marca: undefined })} options={ESCOPOS} />
          </Field>
          {alvoCampo()}
          <Field label="A partir de (quantidade)" error={erros.qtd_minima} hint="Vazio = sem mínimo">
            <Input className="num" inputMode="decimal" value={form.qtd_minima ?? ""} onChange={(e) => setForm({ ...form, qtd_minima: e.target.value })} />
          </Field>
          <Field label="Preço" req error={erros.tipo_ajuste}>
            <Select value={form.tipo_ajuste} onChange={(e) => setForm({ ...form, tipo_ajuste: e.target.value as Form["tipo_ajuste"] })} options={[{ value: "valor", label: "Preço fixo (R$)" }, { value: "percentual", label: "Ajuste sobre a tabela (%)" }]} />
          </Field>
          <Field label={form.tipo_ajuste === "valor" ? "Valor unitário (R$)" : "Ajuste (%) — negativo = desconto"} req error={erros.valor}>
            <Input className="num" inputMode="decimal" value={form.valor ?? ""} onChange={(e) => setForm({ ...form, valor: e.target.value })} />
          </Field>
          <Field label="Início da vigência" error={erros.inicio}>
            <Input type="date" value={form.inicio ?? ""} onChange={(e) => setForm({ ...form, inicio: e.target.value })} />
          </Field>
          <Field label="Fim da vigência" error={erros.fim} hint="O último dia está incluído">
            <Input type="date" value={form.fim ?? ""} onChange={(e) => setForm({ ...form, fim: e.target.value })} />
          </Field>
          <Field como="div" label="Cliente" error={erros.cliente_id} hint="Vazio = qualquer cliente">
            {form.cliente_id ? (
              <div className="inline-pick">
                <span>{form.clienteNome}</span>
                <button type="button" className="btn sm" onClick={() => setForm({ ...form, cliente_id: undefined, clienteNome: undefined })}>Remover</button>
              </div>
            ) : (
              <BuscaSelect
                label="Cliente"
                placeholder="Digite o nome ou o documento"
                buscar={buscarClientesCadastro}
                recentes={RECENTES_CLIENTE}
                render={(p, q) => <PessoaSugerida nome={p.nome} documento={p.documento_formatado} q={q} />}
                onPick={(p) => setForm({ ...form, cliente_id: p.id, clienteNome: p.nome })}
              />
            )}
          </Field>
          <Field label="Prioridade" error={erros.prioridade} hint="Desempate entre regras iguais; prevalece a maior">
            <Input className="num" inputMode="numeric" value={String(form.prioridade ?? 0)} onChange={(e) => setForm({ ...form, prioridade: Number(e.target.value.replace(/[^\d-]/g, "")) || 0 })} />
          </Field>
          <div className="f">
            <span>Regra ativa</span>
            <Switch checked={form.ativo !== false} onChange={(v) => setForm({ ...form, ativo: v })} label="Regra ativa" />
          </div>
          {erros._ && <small className="err s2">{erros._}</small>}
        </div>
      ) : (
        <CorpoDaLista
          q={lista}
          oque="as regras de preço"
        >
          <>
          <AvisoAtualizar q={lista} />
          <p className="muted" style={{ marginTop: 0 }}>
            Prevalece a regra mais específica: item, variação, categoria, marca e, por fim, todos os itens. Na mesma especificidade, a de maior quantidade mínima. Pedidos já registrados não são alterados.
          </p>
          {editar && (
            <button className="btn" onClick={novo}>
              <Plus className="ic" />
              Nova regra
            </button>
          )}
          {(lista.data ?? []).length === 0 ? (
            <Empty title="Sem regras" text="Sem regras, esta tabela aplica o preço de cada produto." />
          ) : (
            <TabelaResponsiva rotulo={`Regras de preço · ${tabela?.nome ?? ""}`} semEnvoltorioDesktop className="table-wrap">
              <table className="lp-quebra regras-tabela">
                <thead>
                  <tr>
                    <th>Vale para</th>
                    <th className="r">A partir de</th>
                    <th>Vigência</th>
                    <th>Preço</th>
                    <th className="r">Prioridade</th>
                    <ThAcoes />
                  </tr>
                </thead>
                <tbody>
                  {(lista.data ?? []).map((r) => (
                    <tr key={r.id} style={r.ativo ? undefined : { opacity: 0.55 }}>
                      <td>
                        {r.item_id ? <CelulaProduto foto={r.foto_id}>{textoRegra(r)}</CelulaProduto> : textoRegra(r)}
                      </td>
                      <td className="r num">{Number(r.qtd_minima) ? qtd(r.qtd_minima) : "—"}</td>
                      <td className="muted">{r.inicio || r.fim ? `${r.inicio ? dia(r.inicio) : "…"} a ${r.fim ? dia(r.fim) : "…"}` : "Sempre"}</td>
                      <td className="num">{preco(r)}</td>
                      <td className="r num">{r.prioridade}</td>
                      <td className="r">
                        {editar && (
                          <button className="icon-btn" aria-label="Editar regra" onClick={() => abrir(r)}>
                            <PencilSimple className="ic" />
                          </button>
                        )}
                        {can("itens.auxiliares.excluir") && !!tabela?.pode_alterar && (
                          <button className="icon-btn rm" aria-label="Excluir regra" onClick={() => excluir(r)}>
                            <Trash className="ic" />
                          </button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </TabelaResponsiva>
          )}
        </>
        </CorpoDaLista>
      )}
    </Modal>
  );
}
