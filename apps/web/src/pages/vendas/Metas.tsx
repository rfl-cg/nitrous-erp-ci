import { msgErro, msgErroSimples, errosDeCampos } from "../../lib/erro";
import { acaoConflitoDeEdicao } from "../../lib/versao-edicao";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { CopySimple, PencilSimple, Plus, Target, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Field, Input, Modal, Select, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio } from "../../ui/ErroCarregar";
import { OQUE } from "../../lib/nomes-apoio";
import { fmtMesAno, mesAnterior, mesISO } from "../../lib/datas";
import { useFuncionariosOpcoes, useLojas } from "../../lib/listas-apoio";
import { numeroPlano } from "../../lib/numeros";
import { SelectBusca } from "../../ui/SelectBusca";

type Meta = Schemas["MetaVenda"];
type Edicao = { id?: string; versao?: string; mes: string; loja_id: string; vendedor_id: string; valor: string };

const mesAtual = () => mesISO();
const mesRotulo = (m: string) => {
  const [a, n] = m.split("-").map(Number);
  return fmtMesAno(new Date(a, n - 1, 1));
};
const valorCampo = (v: string) => numeroPlano(Number(v), 2);

/** Aba «Metas» de Vendas › Configurações de vendas: meta de faturamento por loja e mês, e por vendedor dentro da loja. */
export function MetasAba() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [mes, setMes] = useState(mesAtual());
  const [loja, setLoja] = useState("");
  const lojas = useLojas();
  const funcs = useFuncionariosOpcoes();
  const [edit, setEdit] = useState<Edicao | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const editar = can("vendas.metas.editar");
  const mesOk = /^\d{4}-\d{2}$/.test(mes);
  const lista = useQuery({
    queryKey: ["metas-venda", mes, loja],
    enabled: mesOk,
    queryFn: () => api.call(api.client.GET("/metas-venda", { params: { query: { mes, loja_id: loja || undefined } } })),
  });
  const inv = () => qc.invalidateQueries({ queryKey: ["metas-venda"] }).then(() => qc.invalidateQueries({ queryKey: ["painel"] }));
  const nova = (): Edicao => ({ mes: mesOk ? mes : mesAtual(), loja_id: loja || (lojas.data?.length === 1 ? lojas.data[0].id : ""), vendedor_id: "", valor: "" });
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const body = { versao: edit.versao, mes: edit.mes, loja_id: edit.loja_id, vendedor_id: edit.vendedor_id || undefined, valor: edit.valor };
    try {
      if (edit.id) await api.call(api.client.PUT("/metas-venda/{id}", { params: { path: { id: edit.id } }, body }));
      else await api.call(api.client.POST("/metas-venda", { body }));
      toast("Meta salva");
      setEdit(null);
      inv();
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) toast(e.message, "erro", acao);
        else setErros(errosDeCampos(e, "valor"));
      } else toast(msgErro(e, "Não foi possível salvar."), "erro");
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-85: o duplo clique não manda dois pedidos
  const copiar = async () => {
    try {
      const r = await api.call(api.client.POST("/metas-venda/copiar", { body: { de: mesAnterior(mes), para: mes } }));
      toast(r.copiadas ? `${r.copiadas} meta${r.copiadas === 1 ? "" : "s"} copiada${r.copiadas === 1 ? "" : "s"} de ${mesRotulo(mesAnterior(mes))}` : "Nada para copiar: o mês anterior não tem metas novas para este mês");
      inv();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível copiar."), "erro");
    }
  };
  const itens: Meta[] = lista.data ?? [];
  return (
    <div className="fsec" data-testid="aba-metas">
      <header>
        <h2>Metas de venda</h2>
        <p>Meta mensal de vendas por loja (e, opcionalmente, por vendedor). O Painel compara o realizado com o ritmo esperado e a comissão do vendedor.</p>
        {editar && (
          <button className="btn hbtn" onClick={() => setEdit(nova())} data-testid="nova-meta">
            <Plus className="ic" />
            Nova meta
          </button>
        )}
      </header>
      {/* UX-48: lojas e vendedores alimentam o filtro e a janela da meta; com a janela aberta a faixa é a dela (uma só na tela) */}
      {!edit && <ErroApoio consultas={[[lojas, OQUE.lojas], [funcs, OQUE.vendedores]]} />}
      <div className="fgrid" style={{ gridTemplateColumns: "minmax(0, 200px) minmax(0, 240px) auto", alignItems: "end", marginBottom: 14 }}>
        <Field label="Mês">
          <Input type="month" value={mes} onChange={(e) => setMes(e.target.value)} aria-label="Mês das metas" data-testid="meta-mes" />
        </Field>
        <Field label="Loja">
          <Select value={loja} onChange={(e) => setLoja(e.target.value)} placeholder="Todas as lojas" options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aria-label="Filtrar por loja" />
        </Field>
        {editar && mesOk && (
          <button className="btn ghost" onClick={copiar} data-testid="copiar-metas">
            <CopySimple className="ic" />
            Copiar de {mesRotulo(mesAnterior(mes))}
          </button>
        )}
      </div>
      {!mesOk ? (
        <Empty icon={<Target />} title="Selecione um mês" text="Informe o mês das metas." />
      ) : (
        <CorpoDaLista
          q={lista}
          oque="as metas"
          vazio={itens.length === 0 ? <Empty icon={<Target />} title={`Sem metas em ${mesRotulo(mes)}`} text={editar ? "Cadastre a meta de cada loja, ou copie as do mês anterior." : "Ainda não há metas neste mês."} /> : null}
        >
          <TabelaResponsiva rotulo="Metas de venda" semEnvoltorioDesktop className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Loja</th>
                  <th>Vendedor</th>
                  <th className="r">Meta do mês</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itens.map((m) => (
                  <tr key={m.id} data-testid="linha-meta">
                    <td>{m.loja_nome}</td>
                    <td>{m.vendedor_id ? m.vendedor_nome : <span className="muted">Toda a loja</span>}</td>
                    <td className="r num">{brl(m.valor)}</td>
                    <td className="r">
                      {editar && (
                        <>
                          <button className="icon-btn" aria-label={`Editar meta de ${m.loja_nome}${m.vendedor_id ? ` / ${m.vendedor_nome}` : ""}`} onClick={() => setEdit({ id: m.id, versao: m.atualizado_em, mes: m.mes, loja_id: m.loja_id, vendedor_id: m.vendedor_id ?? "", valor: valorCampo(m.valor) })}>
                            <PencilSimple className="ic" />
                          </button>
                          <button
                            className="icon-btn rm"
                            aria-label={`Excluir meta de ${m.loja_nome}${m.vendedor_id ? ` / ${m.vendedor_nome}` : ""}`}
                            onClick={async () => {
                              if (!(await confirm("Excluir esta meta?", "Esta ação não pode ser desfeita.", "Excluir", true))) return;
                              try {
                                await api.call(api.client.DELETE("/metas-venda/{id}", { params: { path: { id: m.id } } }));
                                inv();
                              } catch (e) {
                                toast(msgErroSimples(e, "Não foi possível excluir."), "erro");
                              }
                            }}
                          >
                            <Trash className="ic" />
                          </button>
                        </>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
        </CorpoDaLista>
      )}
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar meta" : "Nova meta"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-meta">
              Salvar
            </button>
          </>
        }
      >
        {edit && (
          <>
          <ErroApoio consultas={[[lojas, OQUE.lojas], [funcs, OQUE.vendedores]]} />
          <div className="fgrid" style={{ gridTemplateColumns: "1fr 1fr" }}>
            <Field label="Mês" req error={erros.mes}>
              <Input type="month" value={edit.mes} onChange={(e) => setEdit({ ...edit, mes: e.target.value })} aria-label="Mês da meta" />
            </Field>
            <Field label="Valor da meta" req error={erros.valor} hint="Faturamento do mês, em reais">
              <Input kind="moeda" value={edit.valor} onChange={(e) => setEdit({ ...edit, valor: e.target.value })} aria-label="Valor da meta" placeholder="0,00" />
            </Field>
            <Field label="Loja" req error={erros.loja_id}>
              <Select value={edit.loja_id} onChange={(e) => setEdit({ ...edit, loja_id: e.target.value })} placeholder="Selecione a loja" options={(lojas.data ?? []).map((l) => ({ value: l.id, label: l.nome }))} aria-label="Loja da meta" />
            </Field>
            <Field label="Vendedor" error={erros.vendedor_id} hint="Vazio = meta da loja inteira">
              <SelectBusca value={edit.vendedor_id} onChange={(e) => setEdit({ ...edit, vendedor_id: e.target.value })} placeholder="Toda a loja" options={funcs.data ?? []} aria-label="Vendedor da meta" />
            </Field>
          </div>
          </>
        )}
      </Modal>
      {node}
    </div>
  );
}
