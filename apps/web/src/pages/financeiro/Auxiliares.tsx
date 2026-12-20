import { msgErroSimples } from "../../lib/erro";
import { acaoDoConflito, precondicaoDaColecao } from "../../lib/versao-edicao";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { useOrdem } from "../../ui/useOrdem";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useEffect, useState, type ReactNode } from "react";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { Empty, Field, Input, InputInteiro, Modal, Select, Spinner, Switch, Tabs, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { CamposExtras } from "../cadastros/Auxiliares";
import { CentrosCusto } from "../comum/CentrosCusto";
import { CampoCor, CampoNome, colunaEdicao, GruposBloqueados, SituacoesAuxiliar, type ModuloSituacoes } from "../situacoes/SituacoesAuxiliar";
import { BancoApiSecao } from "./BancoApiSecao";
import { BoletoConfigForm } from "./BoletoConfig";
import { errosDe, FinTabs, n4, OQUE, useFinCategorias, useFinContas, useFinFormas, useFinPlano, useFinSituacoes, useFinTabelasRateio } from "./comum";
import { FUSO_BRASILIA, fmtMesAno, mesISO } from "../../lib/datas";
import { useCentros, useLojas } from "../../lib/listas-apoio";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { parseNum } from "../../lib/numeros";

type Aba = "plano" | "dre" | "contas" | "formas" | "situacoes" | "centros" | "rateios" | "extras" | "emails" | "config" | "conciliacao";
const ABAS: { value: Aba; label: string }[] = [
  { value: "contas", label: "Contas bancárias" },
  { value: "formas", label: "Formas de pagamento" },
  { value: "plano", label: "Plano de contas" },
  { value: "dre", label: "Categorias DRE" },
  { value: "situacoes", label: "Situações" },
  { value: "centros", label: "Centros de custo" },
  { value: "rateios", label: "Tabelas de rateio" },
  { value: "conciliacao", label: "Conciliação bancária" },
  { value: "extras", label: "Campos extras" },
  { value: "emails", label: "Modelos de e-mail" },
  { value: "config", label: "Configurações" },
];
const MODALIDADES = [
  { value: "dinheiro", label: "Dinheiro" },
  { value: "pix", label: "Pix" },
  { value: "cartao_credito", label: "Cartão de crédito" },
  { value: "cartao_debito", label: "Cartão de débito" },
  { value: "boleto", label: "Boleto" },
  { value: "transferencia", label: "Transferência" },
  { value: "cheque", label: "Cheque" },
  { value: "outro", label: "Outro" },
];

export function FinanceiroAuxiliares() {
  const nav = useNavigate();
  const [aba, setAba] = useState<Aba>((new URLSearchParams(location.search).get("aba") as Aba) || "contas");
  const trocar = (v: Aba) => (v === "conciliacao" ? nav({ to: "/financeiro/conciliacao" }) : setAba(v));
  return (
    <>
      <div className="page-head fin-cab reveal" data-m14={useModoUI() === "desktop" ? undefined : ""}>
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Opções auxiliares</h1>
        </div>
      </div>
      <FinTabs />
      {/* a conciliação é outra tela: as setas passam por ela sem abrir */}
      <Tabs items={ABAS} value={aba} onChange={trocar} soFoco={["conciliacao"]} />
      {aba === "plano" && <PlanoEDre />}
      {aba === "dre" && <CategoriasDRE />}
      {aba === "contas" && <ContasBancarias />}
      {aba === "formas" && <Formas />}
      {aba === "situacoes" && <Situacoes />}
      {aba === "centros" && (
        <CentrosCusto
          perm="financeiro.auxiliares"
          testidNome="centro-nome"
          cabecalho={<Cabecalho titulo="Centros de custo" texto="Departamentos ou projetos usados para agrupar receitas e despesas e enxergar o resultado de cada parte do negócio. São os mesmos de compras e vendas." />}
        />
      )}
      {aba === "rateios" && <Rateios />}
      {aba === "extras" && <CamposExtras ENT={{ lancamento: "Lançamentos" }} perm="financeiro.auxiliares" completo texto="Aparecem no cadastro de receitas e despesas, na busca avançada e nos relatórios." exemplo="Ex.: Número do contrato, Setor." />}
      {aba === "emails" && <Emails />}
      {aba === "config" && <Configuracoes />}
    </>
  );
}

function Cabecalho({ titulo, texto, acao }: { titulo: string; texto: string; acao?: ReactNode }) {
  return (
    <header>
      <h2>{titulo}</h2>
      <p>{texto}</p>
      {acao}
    </header>
  );
}

const BtnNovo = ({ onClick, children, testid }: { onClick: () => void; children: ReactNode; testid?: string }) => (
  <button className="btn hbtn" onClick={onClick} data-testid={testid}>
    <Plus className="ic" />
    {children}
  </button>
);

// Resumo do mês junto ao plano. A DRE gerencial continua disponível para abrir o relatório completo.
function PlanoEDre() {
  const can = useCan();
  const mes = mesISO();
  const podeVerDre = can("financeiro.relatorios.ver");
  const dre = useQuery({
    queryKey: ["fin-dre-plano", mes],
    enabled: podeVerDre,
    queryFn: () => api.call(api.client.GET("/financeiro/dre", { params: { query: { de: mes, ate: mes, buscar_por: "competencia" } } })),
  });
  const linhas = (dre.data?.linhas ?? []).filter(linha => linha.nivel === 1);
  const indice = linhas.findIndex(linha => /^pró-labore(?:$|[ (])/i.test(linha.nome));
  const trecho = indice < 0 ? [] : linhas.slice(Math.max(0, indice - 7), indice + 2);
  return <div className={podeVerDre ? "fin-plano-dre" : undefined}>
    <PlanoContas />
    {podeVerDre && <section className="fsec fin-plano-dre-resumo" aria-label="Resumo da DRE">
      <Cabecalho titulo="DRE" texto={fmtMesAno(new Date(), FUSO_BRASILIA)}
        acao={<Link to="/financeiro/dre" className="btn">Abrir DRE</Link>} />
      {dre.isLoading ? <Spinner /> : dre.isError ? <p role="status">Não foi possível carregar a DRE do mês.</p> :
        trecho.length > 0 && <dl>{trecho.map(linha => <div key={linha.id ?? linha.nome} className={/^pró-labore/i.test(linha.nome) ? "fin-indicador-prolabore" : linha.tipo === "totalizador" ? "fin-plano-dre-total" : undefined}>
          <dt>{linha.tipo === "totalizador" ? "= " : linha.tipo === "despesa" ? "− " : ""}{linha.nome}</dt><dd className="num">{brl(linha.total)}</dd>
        </div>)}</dl>}
    </section>}
  </div>;
}

// ---------- Plano de contas ----------
function PlanoContas() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const lista = useFinPlano();
  const [q, setQ] = useState("");
  const [edit, setEdit] = useState<{ id?: string; versao?: string; mae: string; nome: string; ativo: boolean } | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const maes = (lista.data ?? []).filter((p) => p.nivel === 2);
  const visiveis = (lista.data ?? []).filter((p) => !q || p.nome.toLowerCase().includes(q.toLowerCase()) || p.codigo.startsWith(q));
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    try {
      if (edit.id) await api.call(api.client.PUT("/financeiro/plano-contas/{id}", { params: { path: { id: edit.id } }, body: { nome: edit.nome, ativo: edit.ativo, versao: edit.versao } }));
      else await api.call(api.client.POST("/financeiro/plano-contas", { body: { conta_mae_id: edit.mae, nome: edit.nome, ativo: edit.ativo } }));
      qc.invalidateQueries({ queryKey: ["fin-plano"] });
      toast("Conta salva");
      setEdit(null);
    } catch (e) {
      const acao = acaoDoConflito(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-84: o duplo clique em «Salvar» não manda dois pedidos
  const excluir = async (p: Schemas["FinPlanoConta"]) => {
    if (!(await confirm(`Excluir ${p.codigo} ${p.nome}?`, "Só contas sem lançamentos podem ser excluídas.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/financeiro/plano-contas/{id}", { params: { path: { id: p.id } } }));
      qc.invalidateQueries({ queryKey: ["fin-plano"] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  return (
    <div className="fsec">
      <Cabecalho titulo="Plano de contas" texto="As categorias que classificam cada receita e despesa, organizadas por classificação e agrupadas em contas mãe." acao={can("financeiro.auxiliares.criar") && <BtnNovo onClick={() => setEdit({ mae: maes[0]?.id ?? "", nome: "", ativo: true })} testid="nova-conta-plano">Nova conta do plano</BtnNovo>} />
      <div className="toolbar" style={{ marginBottom: 10 }}>
        <label className="filter-input">
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Buscar por nome ou código" aria-label="Buscar conta do plano" />
        </label>
      </div>
      <CorpoDaLista q={lista} oque="o plano de contas">
        <TabelaResponsiva rotulo="Plano de contas" semEnvoltorioDesktop colunas={[{ id: "0", label: "Classificação", prioridade: 1 }, { id: "1", label: "Nome", prioridade: 1, principal: true }, { id: "2", label: "Movimentação", prioridade: 2 }, { id: "3", label: "Grupo do DRE", prioridade: 2 }, { id: "4", label: "", prioridade: 1 }]}><table className="fin-tree">
          <thead>
            <tr>
              <th>Classificação</th>
              <th>Nome</th>
              <th>Movimentação</th>
              <th>Grupo do DRE</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {visiveis.map((p) => (
              <tr key={p.id} className={p.nome === "Pró-labore" ? "filha fin-indicador-prolabore" : p.nivel === 1 ? "grupo" : p.nivel === 2 ? "mae" : "filha"} style={!p.ativo ? { opacity: 0.55 } : undefined}>
                <td className="mono">{p.codigo}</td>
                <td>
                  {p.nome}
                  {!p.ativo && <span className="pill-t">Inativa</span>}
                </td>
                <td>{p.nivel === 3 ? <span className={`status ${p.movimentacao === "pagamento" ? "sit-vermelho" : "sit-verde"}`}>{p.movimentacao === "pagamento" ? "Pagamentos" : "Recebimentos"}</span> : ""}</td>
                <td>{p.nivel === 3 ? p.categoria_dre || <span className="muted">Não mostrar no DRE</span> : <span className="muted">—</span>}</td>
                <td className="r">
                  {can("financeiro.auxiliares.editar") && (
                    <button className="icon-btn" aria-label={`Editar ${p.nome}`} onClick={() => setEdit({ id: p.id, versao: p.atualizado_em, mae: p.parent_id ?? "", nome: p.nome, ativo: p.ativo })}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {can("financeiro.auxiliares.excluir") && p.nivel === 3 && !p.sistema && (
                    <button className="icon-btn rm" aria-label={`Excluir ${p.nome}`} onClick={() => excluir(p)}>
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar conta" : "Nova conta"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-conta-plano">
              {edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        {edit && (
          <div className="fgrid g2">
            {!edit.id && (
              <Field label="Conta mãe" req span={2} error={erros.conta_mae_id} hint="A conta fica abaixo da conta mãe e classifica pagamentos ou recebimentos">
                <Select value={edit.mae} onChange={(e) => setEdit({ ...edit, mae: e.target.value })} options={maes.map((m) => ({ value: m.id, label: `${m.codigo} - ${m.nome}` }))} />
              </Field>
            )}
            <Field label="Nome" req span={2} error={erros.nome}>
              <Input value={edit.nome} onChange={(e) => setEdit({ ...edit, nome: e.target.value })} data-testid="conta-plano-nome" />
            </Field>
            <Field label="Ativa">
              <Switch checked={edit.ativo} onChange={(v) => setEdit({ ...edit, ativo: v })} label="Ativa" />
            </Field>
          </div>
        )}
      </Modal>
      {node}
    </div>
  );
}

// ---------- Categorias da DRE ----------
const TIPO_DRE: Record<string, string> = { receita: "(+) Receita", despesa: "(−) Despesa", totalizador: "(=) Totalizador" };

function CategoriasDRE() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const lista = useFinCategorias();
  const plano = useFinPlano();
  const { itens, props, controles } = useOrdem(lista.data, async (ids) => {
    const atual = await api.call(api.client.PUT("/financeiro/categorias-dre/ordem", { body: { ids, ...precondicaoDaColecao(lista.data) } }));
    qc.setQueryData(["fin-categorias"], atual);
  }, can("financeiro.auxiliares.editar"));
  const [edit, setEdit] = useState<(Schemas["FinCategoriaDREInput"] & { id?: string; conta_ids: string[] }) | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const grupos = (lista.data ?? []).filter((c) => !c.parent_id);
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const { id, ...body } = edit;
    try {
      if (id) await api.call(api.client.PUT("/financeiro/categorias-dre/{id}", { params: { path: { id } }, body }));
      else await api.call(api.client.POST("/financeiro/categorias-dre", { body }));
      qc.invalidateQueries({ queryKey: ["fin-categorias"] });
      qc.invalidateQueries({ queryKey: ["fin-plano"] });
      toast("Categoria salva");
      setEdit(null);
    } catch (e) {
      const acao = acaoDoConflito(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-84: o duplo clique em «Salvar» não manda dois pedidos
  const excluir = async (c: Schemas["FinCategoriaDRE"]) => {
    if (!(await confirm(`Excluir ${c.nome}?`, "As categorias usadas pelo sistema e as que têm contas ligadas não podem ser excluídas.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/financeiro/categorias-dre/{id}", { params: { path: { id: c.id } } }));
      qc.invalidateQueries({ queryKey: ["fin-categorias"] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  const mov = edit?.tipo === "receita" ? "recebimento" : edit?.tipo === "despesa" ? "pagamento" : "";
  const contasPossiveis = (plano.data ?? []).filter((p) => p.nivel === 3 && p.movimentacao === mov);
  return (
    <div className="fsec">
      <Cabecalho titulo="Categorias DRE" texto="Grupos e subcategorias que montam as linhas da DRE gerencial, na ordem desta lista. Arraste para reordenar." acao={can("financeiro.auxiliares.criar") && <BtnNovo onClick={() => setEdit({ nome: "", tipo: "despesa", ativo: true, conta_ids: [] })}>Nova categoria DRE</BtnNovo>} />
      <CorpoDaLista q={lista} oque="as categorias do DRE">
        <TabelaResponsiva rotulo="Categorias DRE" semEnvoltorioDesktop><table className="fin-tree">
          <thead>
            <tr>
              <ThAcoes style={{ width: 30 }} rotulo="Reordenar" />
              <th>Nome</th>
              <th>Tipo</th>
              <th>Contas do plano</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {itens.map((c) => (
              <tr key={c.id} {...props(c.id)} className={`${props(c.id).className} ${c.parent_id ? "filha" : "grupo"}`}>
                <td className="handle">
                  {controles(c.id, c.nome)}
                </td>
                <td>
                  {c.nome}
                  {c.padrao && <span className="pill-t">Padrão</span>}
                  {!c.ativo && <span className="pill-t">Inativa</span>}
                </td>
                <td>{TIPO_DRE[c.tipo]}</td>
                <td className="muted">{c.contas.length ? c.contas.map((x) => `${x.codigo} ${x.nome}`).join(", ") : "—"}</td>
                <td className="r">
                  {can("financeiro.auxiliares.editar") && (
                    <button className="icon-btn" aria-label={`Editar ${c.nome}`} onClick={() => setEdit({ id: c.id, versao: c.atualizado_em, parent_id: c.parent_id ?? undefined, nome: c.nome, tipo: c.tipo, ativo: c.ativo, conta_ids: c.contas.map((x) => x.id) })}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {can("financeiro.auxiliares.excluir") && !c.padrao && (
                    <button className="icon-btn rm" aria-label={`Excluir ${c.nome}`} onClick={() => excluir(c)}>
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        wide
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar categoria DRE" : "Nova categoria DRE"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado}>
              {edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        <ErroApoio consultas={[[plano, OQUE.plano]]} />
        {edit && (
          <>
            <div className="fgrid g2">
              <Field label="Grupo" hint="Sem grupo, a categoria é uma linha principal da DRE" error={erros.parent_id}>
                <Select value={edit.parent_id ?? ""} onChange={(e) => setEdit({ ...edit, parent_id: e.target.value || undefined })} placeholder="Nenhum" options={grupos.filter((g) => g.id !== edit.id).map((g) => ({ value: g.id, label: `${TIPO_DRE[g.tipo].slice(0, 3)} ${g.nome}` }))} />
              </Field>
              <Field label="Tipo" req hint="Receita soma, despesa subtrai, totalizador acumula" error={erros.tipo}>
                <Select value={edit.tipo} onChange={(e) => setEdit({ ...edit, tipo: e.target.value as never, conta_ids: [] })} options={Object.entries(TIPO_DRE).map(([value, label]) => ({ value, label }))} />
              </Field>
              <Field label="Nome" req span={2} error={erros.nome}>
                <Input value={edit.nome} onChange={(e) => setEdit({ ...edit, nome: e.target.value })} />
              </Field>
              <Field label="Ativa" hint="Inativa some do relatório sem perder as contas">
                <Switch checked={edit.ativo ?? true} onChange={(v) => setEdit({ ...edit, ativo: v })} label="Ativa" />
              </Field>
            </div>
            {edit.tipo !== "totalizador" && (
              <>
                <h3 style={{ margin: "16px 0 6px", fontSize: 13.5 }}>Vincule as contas do plano de contas</h3>
                <p className="muted" style={{ margin: "0 0 8px", fontSize: 12.5 }}>
                  Os lançamentos dessas contas são somados nesta linha da DRE. Uma conta só pode estar em uma categoria. {erros.conta_ids}
                </p>
                <div className="toggles" style={{ maxHeight: 220, overflow: "auto", margin: 0 }}>
                  {contasPossiveis.map((p) => (
                    <label key={p.id}>
                      <input type="checkbox" checked={edit.conta_ids.includes(p.id)} onChange={(e) => setEdit({ ...edit, conta_ids: e.target.checked ? [...edit.conta_ids, p.id] : edit.conta_ids.filter((x) => x !== p.id) })} />
                      {p.codigo} {p.nome}
                      {p.categoria_dre && p.categoria_dre_id !== edit.id && <small className="muted"> (hoje em {p.categoria_dre})</small>}
                    </label>
                  ))}
                </div>
              </>
            )}
          </>
        )}
      </Modal>
      {node}
    </div>
  );
}

// ---------- Contas bancárias ----------
type ContaEdit = Schemas["ContaBancariaInput"] & { id?: string; saldo_inicial: string };

function ContasBancarias() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const lista = useFinContas();
  const lojas = useLojas();
  const [edit, setEdit] = useState<ContaEdit | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const todasLojas = (lojas.data ?? []).map((l) => l.id);
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const { id, ...body } = edit;
    try {
      if (id) await api.call(api.client.PUT("/financeiro/contas-bancarias/{id}", { params: { path: { id } }, body }));
      else await api.call(api.client.POST("/financeiro/contas-bancarias", { body }));
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
      toast("Conta salva");
      setEdit(null);
    } catch (e) {
      const acao = acaoDoConflito(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-84: o duplo clique em «Salvar» não manda dois pedidos
  const excluir = async (c: Schemas["ContaBancaria"]) => {
    if (!(await confirm(`Excluir ${c.nome}?`, "Contas com lançamentos ou formas de pagamento ligados não podem ser excluídas; inative-as.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/financeiro/contas-bancarias/{id}", { params: { path: { id: c.id } } }));
      qc.invalidateQueries({ queryKey: ["fin-contas"] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  const d = lista.data;
  return (
    <div className="fsec">
      <Cabecalho
        titulo="Contas bancárias"
        texto="Onde o dinheiro entra e sai. Importe o extrato em .OFX para conciliar."
        acao={
          <>
            {can("financeiro.baixar") && (
              <Link to="/financeiro/conciliacao" search={{ importar: "1" } as never} className="btn" data-testid="importar-extrato-conta">
                Importar extrato bancário
              </Link>
            )}
            {can("financeiro.auxiliares.criar") && <BtnNovo onClick={() => setEdit({ nome: "", modalidade: "pj", integracao: "ofx", saldo_inicial: "", regra_cpf_cnpj: true, regra_exata: true, regra_aproximada: true, regra_descricao: false, ativo: true, loja_ids: todasLojas })} testid="nova-conta">Nova conta bancária</BtnNovo>}
          </>
        }
      />
      {d && (
        <div className="fin-contas-cards">
          <div>
            <span>Saldo total das contas ({d.ativas} ativas)</span>
            <b className={parseNum(d.saldo_total) < 0 ? "fin-neg" : ""}>{brl(d.saldo_total)}</b>
          </div>
          <div>
            <span>Contas integradas (Open Finance)</span>
            <b>
              {d.integradas} de {d.items.length}
            </b>
          </div>
          <div>
            <span>Conciliações pendentes</span>
            <b>{d.conciliacoes_pendentes}</b>
          </div>
        </div>
      )}
      <CorpoDaLista q={lista} oque="as contas bancárias">
        <TabelaResponsiva rotulo="Contas bancárias" semEnvoltorioDesktop><table>
          <thead>
            <tr>
              <th>Conta</th>
              <th>Agência / Conta</th>
              <th className="r">Saldo</th>
              <th>Integração</th>
              <th>Chave Pix</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {(d?.items ?? []).map((c) => (
              <tr key={c.id} style={!c.ativo ? { opacity: 0.55 } : undefined} data-testid="linha-conta">
                <td>
                  <b>{c.nome}</b>
                  <small className="muted" style={{ display: "block" }}>{c.banco || "—"}</small>
                </td>
                <td className="mono">{c.agencia || c.conta ? `${c.agencia || "—"} / ${c.conta || "—"}` : "—"}</td>
                <td className={`r num ${parseNum(c.saldo) < 0 ? "fin-neg" : ""}`}>{brl(c.saldo)}</td>
                <td>{{ ofx: "OFX", open_finance: "Open Finance", nenhuma: "Sem extrato" }[c.integracao]}</td>
                <td className="mono" data-testid="conta-pix">{c.pix_chave || c.pix_chave_mascarada || <span className="muted">—</span>}</td>
                <td className="r">
                  {can("financeiro.auxiliares.editar") && (
                    <button className="icon-btn" aria-label={`Editar ${c.nome}`} onClick={() => setEdit({
                      id: c.id, versao: c.atualizado_em, nome: c.nome, banco: c.banco, agencia: c.agencia, conta: c.conta,
                      modalidade: c.modalidade, codigo_contabil: c.codigo_contabil, integracao: c.integracao,
                      pix_tipo: c.pix_tipo || undefined, pix_chave: c.pix_chave, regra_cpf_cnpj: c.regra_cpf_cnpj,
                      regra_exata: c.regra_exata, regra_aproximada: c.regra_aproximada, regra_descricao: c.regra_descricao,
                      saldo_inicial: c.saldo_inicial, ativo: c.ativo, loja_ids: c.loja_ids,
                    })}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {can("financeiro.auxiliares.excluir") && (
                    <button className="icon-btn rm" aria-label={`Excluir ${c.nome}`} onClick={() => excluir(c)}>
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        wide
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar conta bancária" : "Nova conta bancária"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-conta">
              {edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        <ErroApoio consultas={[[lojas, OQUE.lojas]]} />
        {edit && (
          <>
            {erros._ && <div className="note warn">{erros._}</div>}
            <div className="fgrid g4">
              <Field label="Nome da conta" req span={2} error={erros.nome}>
                <Input value={edit.nome} onChange={(e) => setEdit({ ...edit, nome: e.target.value })} data-testid="conta-nome" />
              </Field>
              <Field label="Banco">
                <Input value={edit.banco ?? ""} onChange={(e) => setEdit({ ...edit, banco: e.target.value })} />
              </Field>
              <Field label="Modalidade da conta">
                <Select value={edit.modalidade ?? "pj"} onChange={(e) => setEdit({ ...edit, modalidade: e.target.value as never })} options={[{ value: "pj", label: "Conta empresarial (PJ)" }, { value: "pf", label: "Pessoa física (PF)" }]} />
              </Field>
              <Field label="Agência">
                <Input value={edit.agencia ?? ""} onChange={(e) => setEdit({ ...edit, agencia: e.target.value })} placeholder="0000" />
              </Field>
              <Field label="Conta (com dígito)">
                <Input value={edit.conta ?? ""} onChange={(e) => setEdit({ ...edit, conta: e.target.value })} placeholder="0000000-0" />
              </Field>
              <Field label="Código contábil">
                <Input value={edit.codigo_contabil ?? ""} onChange={(e) => setEdit({ ...edit, codigo_contabil: e.target.value })} />
              </Field>
              <Field label="Saldo inicial (R$)" error={erros.saldo_inicial}>
                <Input inputMode="decimal" value={edit.saldo_inicial} onChange={(e) => setEdit({ ...edit, saldo_inicial: e.target.value })} placeholder="0,00" />
              </Field>
              <Field label="Importação do extrato" span={2}>
                <Select value={edit.integracao ?? "ofx"} onChange={(e) => setEdit({ ...edit, integracao: e.target.value as never })} options={[{ value: "ofx", label: "Importar extrato manualmente (.OFX)" }, { value: "open_finance", label: "Integrar automaticamente (Open Finance)" }, { value: "nenhuma", label: "Cadastrar sem extrato" }]} />
              </Field>
              <Field label="Tipo da chave Pix">
                <Select value={edit.pix_tipo ?? ""} onChange={(e) => setEdit({ ...edit, pix_tipo: (e.target.value || undefined) as never })} placeholder="Sem chave" options={[{ value: "cpf", label: "CPF" }, { value: "cnpj", label: "CNPJ" }, { value: "email", label: "E-mail" }, { value: "telefone", label: "Telefone" }, { value: "aleatoria", label: "Aleatória" }]} />
              </Field>
              <Field label="Chave Pix" error={erros.pix_chave ?? erros.pix_tipo}>
                <Input value={edit.pix_chave ?? ""} onChange={(e) => setEdit({ ...edit, pix_chave: e.target.value })} />
              </Field>
            </div>
            {edit.id && can("financeiro.bancos.api.ver|financeiro.bancos.api.configurar") && <BancoApiSecao contaId={edit.id} bancoNome={edit.banco} />}
            <h3 style={{ margin: "16px 0 6px", fontSize: 13.5 }}>Regras de conciliação</h3>
            <div className="toggles" style={{ margin: 0 }}>
              {(
                [
                  ["regra_cpf_cnpj", "Correspondência por CPF/CNPJ", "Mesmo valor e mesmo CPF/CNPJ de quem pagou ou recebeu"],
                  ["regra_exata", "Correspondência exata", "Mesmo valor e mesma data de vencimento"],
                  ["regra_aproximada", "Correspondência aproximada", "Mesmo valor e vencimento com tolerância de ±5 dias"],
                  ["regra_descricao", "Correspondência por descrição", "Mesmo valor e descrição parecida (≥ 80%)"],
                ] as const
              ).map(([k, nome, ajuda]) => (
                <label key={k}>
                  <input type="checkbox" checked={!!edit[k]} onChange={(e) => setEdit({ ...edit, [k]: e.target.checked })} />
                  <span>
                    {nome}
                    <small className="muted" style={{ display: "block" }}>{ajuda}</small>
                  </span>
                </label>
              ))}
            </div>
            <h3 style={{ margin: "16px 0 6px", fontSize: 13.5 }}>Lojas onde esta conta fica disponível</h3>
            <div className="toggles" style={{ margin: 0 }}>
              {(lojas.data ?? []).map((l) => (
                <label key={l.id}>
                  <input type="checkbox" checked={(edit.loja_ids ?? []).includes(l.id)} onChange={(e) => setEdit({ ...edit, loja_ids: e.target.checked ? [...(edit.loja_ids ?? []), l.id] : (edit.loja_ids ?? []).filter((x) => x !== l.id) })} />
                  {l.nome}
                </label>
              ))}
            </div>
            {edit.id && (
              <label className="fin-bool" style={{ marginTop: 12 }}>
                <label>
                  <input type="checkbox" checked={edit.ativo ?? true} onChange={(e) => setEdit({ ...edit, ativo: e.target.checked })} />
                  Conta ativa
                </label>
              </label>
            )}
          </>
        )}
      </Modal>
      {node}
    </div>
  );
}

// ---------- Formas de pagamento ----------
type FormaEdit = Schemas["FinFormaPagamentoInput"] & { id?: string };

function Formas() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const lista = useFinFormas();
  const contas = useFinContas();
  const [edit, setEdit] = useState<FormaEdit | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const { id, ...body } = edit;
    try {
      if (id) await api.call(api.client.PUT("/financeiro/formas-pagamento/{id}", { params: { path: { id } }, body }));
      else await api.call(api.client.POST("/financeiro/formas-pagamento", { body }));
      qc.invalidateQueries({ queryKey: ["fin-formas"] });
      qc.invalidateQueries({ queryKey: ["formas-pagamento"] });
      toast("Forma de pagamento salva");
      setEdit(null);
    } catch (e) {
      const acao = acaoDoConflito(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-84: o duplo clique em «Salvar» não manda dois pedidos
  const excluir = async (f: Schemas["FinFormaPagamento"]) => {
    if (!(await confirm(`Excluir ${f.nome}?`, "Formas já usadas em vendas ou lançamentos não podem ser excluídas; desative-as.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/financeiro/formas-pagamento/{id}", { params: { path: { id: f.id } } }));
      qc.invalidateQueries({ queryKey: ["fin-formas"] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  const editar = (f: Schemas["FinFormaPagamento"]): FormaEdit => ({
    id: f.id,
    versao: f.atualizado_em,
    nome: f.nome,
    tipo: f.tipo,
    ativo: f.ativo,
    conta_bancaria_id: f.conta_bancaria_id ?? undefined,
    disponivel_em: f.disponivel_em,
    confirmacao_automatica: f.confirmacao_automatica,
    max_parcelas: f.max_parcelas,
    intervalo_dias: f.intervalo_dias,
    prazo_primeira_dias: f.prazo_primeira_dias,
    taxa_banco: f.taxa_banco,
    taxa_operadora: f.taxa_operadora,
    juros_multa_pct: f.juros_multa_pct,
    juros_mora_pct: f.juros_mora_pct,
    emite_boleto: f.emite_boleto,
  });
  const DISP: Record<string, ReactNode> = {
    pagar_receber: (
      <>
        <span className="status sit-vermelho">Pagamentos</span> <span className="status sit-verde">Recebimentos</span>
      </>
    ),
    pagar: <span className="status sit-vermelho">Pagamentos</span>,
    receber: <span className="status sit-verde">Recebimentos</span>,
  };
  return (
    <div className="fsec">
      <Cabecalho
        titulo="Formas de pagamento"
        texto="Como o dinheiro entra e sai: para qual conta bancária vai, se já nasce quitado e em quantas parcelas. A modalidade é o tipo da forma."
        acao={can("financeiro.auxiliares.criar") && <BtnNovo onClick={() => setEdit({ nome: "", tipo: "outro", ativo: true, disponivel_em: "pagar_receber", confirmacao_automatica: "nunca", max_parcelas: 12, intervalo_dias: 30, prazo_primeira_dias: 0 })} testid="nova-forma">Nova forma de pagamento</BtnNovo>}
      />
      <CorpoDaLista q={lista} oque="as formas de pagamento">
        <TabelaResponsiva rotulo="Formas de pagamento" semEnvoltorioDesktop colunas={[{ id: "0", label: "Forma de pagamento", prioridade: 1 }, { id: "1", label: "Modalidade", prioridade: 1 }, { id: "2", label: "Conta bancária", prioridade: 2 }, { id: "3", label: "Disponível em", prioridade: 2 }, { id: "4", label: "Parcelas", prioridade: 1 }, { id: "5", label: "", prioridade: 1 }]}><table>
          <thead>
            <tr>
              <th>Forma de pagamento</th>
              <th>Modalidade</th>
              <th>Conta bancária</th>
              <th>Disponível em</th>
              <th>Parcelas</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {(lista.data ?? []).map((f) => (
              <tr key={f.id} style={!f.ativo ? { opacity: 0.55 } : undefined} data-testid="linha-forma">
                <td>
                  <b>{f.nome}</b>
                  {f.confirmacao_automatica === "sempre" && <span className="pill-t">Confirma sozinha</span>}
                  {!f.ativo && <span className="pill-t">Inativa</span>}
                </td>
                <td>{MODALIDADES.find((m) => m.value === f.tipo)?.label ?? (f.tipo === "vale" ? "Vale-compra" : f.tipo)}</td>
                <td>{f.conta_bancaria_nome || <span className="muted">—</span>}</td>
                <td>{DISP[f.disponivel_em]}</td>
                <td className="num">
                  até {f.max_parcelas}× · {f.intervalo_dias} dias
                </td>
                <td className="r">
                  {can("financeiro.auxiliares.editar") && (
                    <button className="icon-btn" aria-label={`Editar ${f.nome}`} onClick={() => setEdit(editar(f))}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {can("financeiro.auxiliares.excluir") && (
                    <button className="icon-btn rm" aria-label={`Excluir ${f.nome}`} onClick={() => excluir(f)}>
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        wide
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar forma de pagamento" : "Nova forma de pagamento"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-forma">
              {edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        <ErroApoio consultas={[[contas, OQUE.contas]]} />
        {edit && (
          <>
            {erros._ && <div className="note warn">{erros._}</div>}
            <div className="fgrid g4">
              <Field label="Nome" req span={2} error={erros.nome}>
                <Input value={edit.nome} onChange={(e) => setEdit({ ...edit, nome: e.target.value })} data-testid="forma-nome" />
              </Field>
              <Field label="Modalidade" req error={erros.tipo} hint="Dinheiro, cartão, boleto, Pix…">
                <Select value={edit.tipo} onChange={(e) => setEdit({ ...edit, tipo: e.target.value as never })} options={edit.tipo === "vale" ? [{ value: "vale", label: "Vale-compra" }, ...MODALIDADES] : MODALIDADES} />
              </Field>
              <Field label="Conta bancária" error={erros.conta_bancaria_id} hint="Destino do dinheiro (recebimento) ou origem (pagamento)">
                <Select value={edit.conta_bancaria_id ?? ""} onChange={(e) => setEdit({ ...edit, conta_bancaria_id: e.target.value || undefined })} placeholder="Nenhuma" options={(contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
              </Field>
              <Field label="Disponível em">
                <Select value={edit.disponivel_em ?? "pagar_receber"} onChange={(e) => setEdit({ ...edit, disponivel_em: e.target.value as never })} options={[{ value: "pagar_receber", label: "Contas a pagar e receber" }, { value: "pagar", label: "Só contas a pagar" }, { value: "receber", label: "Só contas a receber" }]} />
              </Field>
              <Field label="Confirmação automática" hint="Sempre = o lançamento já nasce baixado">
                <Select value={edit.confirmacao_automatica ?? "nunca"} onChange={(e) => setEdit({ ...edit, confirmacao_automatica: e.target.value as never })} options={[{ value: "nunca", label: "Nunca confirmar automático" }, { value: "sempre", label: "Sempre confirmar automático" }]} />
              </Field>
              {/* UX-21b: limites e padrões iguais aos da API (FinFormaPagamentoInput em financeiro/auxiliares.go). */}
              <Field label="Nº máximo de parcelas" error={erros.max_parcelas} hint="0 = 12">
                <InputInteiro min={0} max={120} vazio={0} value={edit.max_parcelas} onChange={(n) => setEdit({ ...edit, max_parcelas: n ?? 0 })} data-testid="forma-max-parcelas" />
              </Field>
              <Field label="Intervalo entre parcelas (dias)" error={erros.intervalo_dias} hint="0 = 30">
                <InputInteiro min={0} max={365} vazio={0} value={edit.intervalo_dias} onChange={(n) => setEdit({ ...edit, intervalo_dias: n ?? 0 })} data-testid="forma-intervalo-dias" />
              </Field>
              <Field label="1ª parcela (dias)" error={erros.prazo_primeira_dias}>
                <InputInteiro min={0} max={365} vazio={0} value={edit.prazo_primeira_dias} onChange={(n) => setEdit({ ...edit, prazo_primeira_dias: n ?? 0 })} data-testid="forma-prazo-primeira" />
              </Field>
              <Field label="Taxa do banco (R$)" error={erros.taxa_banco}>
                <Input inputMode="decimal" value={edit.taxa_banco ?? ""} onChange={(e) => setEdit({ ...edit, taxa_banco: e.target.value })} placeholder="0,00" />
              </Field>
              <Field label="Taxa da operadora (%)" error={erros.taxa_operadora}>
                <Input inputMode="decimal" value={edit.taxa_operadora ?? ""} onChange={(e) => setEdit({ ...edit, taxa_operadora: e.target.value })} placeholder="0,00" />
              </Field>
              <Field label="Multa por atraso (%)" error={erros.juros_multa_pct}>
                <Input inputMode="decimal" value={edit.juros_multa_pct ?? ""} onChange={(e) => setEdit({ ...edit, juros_multa_pct: e.target.value })} placeholder="0,00" />
              </Field>
              <Field label="Juros de mora (%)" error={erros.juros_mora_pct}>
                <Input inputMode="decimal" value={edit.juros_mora_pct ?? ""} onChange={(e) => setEdit({ ...edit, juros_mora_pct: e.target.value })} placeholder="0,00" />
              </Field>
            </div>
            <div className="fin-bool" style={{ marginTop: 12 }}>
              <label>
                <input type="checkbox" checked={!!edit.emite_boleto} onChange={(e) => setEdit({ ...edit, emite_boleto: e.target.checked })} disabled={edit.tipo !== "boleto"} />
                Emitir boletos (só modalidade Boleto)
              </label>
              <label>
                <input type="checkbox" checked={edit.ativo ?? true} onChange={(e) => setEdit({ ...edit, ativo: e.target.checked })} />
                Ativa
              </label>
            </div>
            {erros.emite_boleto && <small className="err">{erros.emite_boleto}</small>}
            {edit.id && edit.emite_boleto && <BoletoConfigForm formaId={edit.id} contaPadrao={edit.conta_bancaria_id} embutido />}
            {!edit.id && edit.emite_boleto && <p className="muted">Salve a forma para configurar o banco, a carteira e o convênio do boleto.</p>}
          </>
        )}
      </Modal>
      {node}
    </div>
  );
}

// ---------- Situações ----------
type SitEdit = Schemas["FinSituacaoInput"] & { id?: string };
const situacaoParaEditor = (s: Schemas["FinSituacao"]): SitEdit => ({ versao: s.atualizado_em, id: s.id, nome: s.nome, cor: s.cor, quitado: s.quitado, padrao: s.padrao, permite_edicao: s.permite_edicao, exibir_listagem: s.exibir_listagem, grupos_bloqueados: s.grupos_bloqueados });
const novaSituacao = (): SitEdit => ({ nome: "", cor: "cinza", quitado: false, padrao: false, permite_edicao: true, exibir_listagem: true, grupos_bloqueados: [] });
const SIM_NAO = [{ value: "1", label: "Sim" }, { value: "0", label: "Não" }];

function Situacoes() {
  // erro-silencioso: o erro da lista sai no CorpoDaLista e no AvisoAtualizar de SituacoesAuxiliar (DUP-225)
  const lista = useFinSituacoes();
  const modulo: ModuloSituacoes<Schemas["FinSituacao"], SitEdit> = {
    permissao: "financeiro.auxiliares",
    lista,
    chaveConsulta: ["fin-situacoes"],
    paraEditor: situacaoParaEditor,
    nova: novaSituacao,
    ordenar: (corpo) => api.call(api.client.PUT("/financeiro/situacoes/ordem", { body: corpo })),
    criar: (body) => api.call(api.client.POST("/financeiro/situacoes", { body })),
    atualizar: (id, body) => api.call(api.client.PUT("/financeiro/situacoes/{id}", { params: { path: { id } }, body })),
    excluir: (s) => api.call(api.client.DELETE("/financeiro/situacoes/{id}", { params: { path: { id: s.id } } })),
    cabecalho: { titulo: "Situações do lançamento", texto: "Cada receita ou despesa recebe uma situação, que define se ela está quitada ou pendente. Arraste as linhas para definir a ordem. Atrasado e Parcial não são situações: saem do vencimento e das baixas.", testidNova: "nova-situacao-fin" },
    colunas: [{ cab: "Lançamento", cel: (s) => (s.quitado ? "Quitado" : "Pendente") }, colunaEdicao("Trava")],
    etiquetaPadrao: (s) => s.sistema,
    podeExcluir: (s) => !s.sistema,
    confirmarExclusao: (s) => ({ titulo: `Excluir ${s.nome}?`, texto: "Situações de fábrica, a padrão e as que têm lançamentos não podem ser excluídas." }),
    modal: { titulo: (e) => (e.id ? "Editar situação" : "Nova situação"), salvar: (e) => (e.id ? "Atualizar" : "Cadastrar") },
    corpo: ({ edit, alterar, erros, grupos, podeGrupos }) => (
      <div className="fgrid g2">
        <CampoNome edit={edit} alterar={alterar} erros={erros} enxuto />
        <CampoCor edit={edit} alterar={alterar} enxuto />
        <Field label="Confirmar lançamento" hint="Sim deixa o lançamento quitado; não, pendente" error={erros.quitado}>
          <Select value={edit.quitado ? "1" : "0"} onChange={(e) => alterar({ ...edit, quitado: e.target.value === "1" })} options={[{ value: "0", label: "Não (pendente)" }, { value: "1", label: "Sim (quitado)" }]} />
        </Field>
        <Field label="Padrão" hint="Pendente: sugerida em todo lançamento novo" error={erros.padrao}>
          <Select value={edit.padrao ? "1" : "0"} onChange={(e) => alterar({ ...edit, padrao: e.target.value === "1" })} options={[{ value: "0", label: "Não" }, { value: "1", label: "Sim" }]} />
        </Field>
        <Field label="Permite edição" hint="Se não, o lançamento nesta situação fica travado">
          <Select value={edit.permite_edicao === false ? "0" : "1"} onChange={(e) => alterar({ ...edit, permite_edicao: e.target.value === "1" })} options={SIM_NAO} />
        </Field>
        <Field label="Exibir na listagem" hint="Se não, os lançamentos nesta situação somem da lista">
          <Select value={edit.exibir_listagem === false ? "0" : "1"} onChange={(e) => alterar({ ...edit, exibir_listagem: e.target.value === "1" })} options={SIM_NAO} />
        </Field>
        {podeGrupos && (
          <div className="f s2">
            <span>Bloqueie grupos de usuários nesta situação</span>
            <GruposBloqueados edit={edit} alterar={alterar} grupos={grupos} comMoldura />
          </div>
        )}
      </div>
    ),
  };
  return <SituacoesAuxiliar m={modulo} />;
}

// ---------- Tabelas de rateio ----------
type RatEdit = { id?: string; versao?: string; nome: string; disponivel_em: "pagar" | "receber" | "pagar_receber"; ativo: boolean; itens: { plano_conta_id: string; centro_custo_id: string; percentual: string }[] };

function Rateios() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const lista = useFinTabelasRateio();
  const plano = useFinPlano();
  const centros = useCentros();
  const [edit, setEdit] = useState<RatEdit | null>(null);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const soma = (edit?.itens ?? []).reduce((s, i) => s + parseNum(i.percentual), 0);
  const salvar = async () => {
    if (!edit) return;
    setErros({});
    const body: Schemas["TabelaRateioInput"] = { versao: edit.versao, nome: edit.nome, disponivel_em: edit.disponivel_em, ativo: edit.ativo, itens: edit.itens.map((i) => ({ plano_conta_id: i.plano_conta_id, centro_custo_id: i.centro_custo_id || undefined, percentual: i.percentual })) };
    try {
      if (edit.id) await api.call(api.client.PUT("/financeiro/tabelas-rateio/{id}", { params: { path: { id: edit.id } }, body }));
      else await api.call(api.client.POST("/financeiro/tabelas-rateio", { body }));
      qc.invalidateQueries({ queryKey: ["fin-rateios"] });
      toast("Tabela de rateio salva");
      setEdit(null);
    } catch (e) {
      const acao = acaoDoConflito(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-84: o duplo clique em «Salvar» não manda dois pedidos
  const excluir = async (t: Schemas["TabelaRateio"]) => {
    if (!(await confirm(`Excluir ${t.nome}?`, "Os lançamentos que já usaram essa divisão não mudam.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/financeiro/tabelas-rateio/{id}", { params: { path: { id: t.id } } }));
      qc.invalidateQueries({ queryKey: ["fin-rateios"] });
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  const mov = edit?.disponivel_em === "pagar" ? "pagamento" : edit?.disponivel_em === "receber" ? "recebimento" : "";
  const planos = (plano.data ?? []).filter((p) => p.nivel === 3 && p.ativo && (!mov || p.movimentacao === mov));
  return (
    <div className="fsec">
      <Cabecalho titulo="Tabelas de rateio" texto="Modelos prontos para dividir uma receita ou despesa entre planos de contas e centros de custo na hora do lançamento. A soma sempre fecha em 100%." acao={can("financeiro.auxiliares.criar") && <BtnNovo onClick={() => setEdit({ nome: "", disponivel_em: "pagar", ativo: true, itens: [{ plano_conta_id: "", centro_custo_id: "", percentual: "100,00" }] })} testid="nova-tabela-rateio">Nova tabela de rateio</BtnNovo>} />
      <CorpoDaLista
        q={lista}
        oque="as tabelas de rateio"
        vazio={(lista.data ?? []).length === 0 ? <Empty title="Nenhuma tabela de rateio cadastrada" text="Guarde uma divisão pronta de receitas e despesas entre planos de contas e centros de custo. No lançamento, basta escolher a tabela." /> : null}
      >
        <TabelaResponsiva rotulo="Tabelas de rateio" semEnvoltorioDesktop><table>
          <thead>
            <tr>
              <th>Nome</th>
              <th>Disponível em</th>
              <th>Divisão</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {(lista.data ?? []).map((t) => (
              <tr key={t.id} style={!t.ativo ? { opacity: 0.55 } : undefined}>
                <td>
                  <b>{t.nome}</b>
                </td>
                <td>{{ pagar: "Contas a pagar", receber: "Contas a receber", pagar_receber: "Pagar e receber" }[t.disponivel_em]}</td>
                <td className="muted">{t.itens.map((i) => `${i.plano_conta_nome} ${n4(parseNum(i.percentual))}%`).join(" · ")}</td>
                <td className="r">
                  {can("financeiro.auxiliares.editar") && (
                    <button className="icon-btn" aria-label={`Editar ${t.nome}`} onClick={() => setEdit({ id: t.id, versao: t.atualizado_em, nome: t.nome, disponivel_em: t.disponivel_em, ativo: t.ativo, itens: t.itens.map((i) => ({ plano_conta_id: i.plano_conta_id, centro_custo_id: i.centro_custo_id ?? "", percentual: n4(parseNum(i.percentual)) })) })}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                  {can("financeiro.auxiliares.excluir") && (
                    <button className="icon-btn rm" aria-label={`Excluir ${t.nome}`} onClick={() => excluir(t)}>
                      <Trash className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        wide
        onClose={() => setEdit(null)}
        title={edit?.id ? "Editar tabela de rateio" : "Nova tabela de rateio"}
        footer={
          <>
            <button className="btn ghost" onClick={() => setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-tabela-rateio">
              {edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        <ErroApoio consultas={[[plano, OQUE.plano], [centros, OQUE.centros]]} />
        {edit && (
          <>
            <div className="fgrid g4">
              <Field label="Nome" req span={2} error={erros.nome}>
                <Input value={edit.nome} onChange={(e) => setEdit({ ...edit, nome: e.target.value })} />
              </Field>
              <Field label="Disponível em" req hint="Trocar zera as contas do rateio">
                <Select value={edit.disponivel_em} onChange={(e) => setEdit({ ...edit, disponivel_em: e.target.value as never, itens: edit.itens.map((i) => ({ ...i, plano_conta_id: "" })) })} options={[{ value: "pagar", label: "Contas a pagar" }, { value: "receber", label: "Contas a receber" }, { value: "pagar_receber", label: "Contas a pagar e receber" }]} />
              </Field>
              <Field label="Ativa">
                <Switch checked={edit.ativo} onChange={(v) => setEdit({ ...edit, ativo: v })} label="Ativa" />
              </Field>
            </div>
            <div className="table-wrap fin-tabela-rateio" style={{ marginTop: 12 }}>
              <TabelaResponsiva rotulo="Itens do rateio" semEnvoltorioDesktop><table className="linhas-cartoes">
                <thead>
                  <tr>
                    <th>Plano de contas</th>
                    <th>Centro de custo</th>
                    <th className="r" style={{ width: 110 }}>%</th>
                    <ThAcoes style={{ width: 40 }} rotulo="Remover" />
                  </tr>
                </thead>
                <tbody>
                  {edit.itens.map((it, i) => (
                    <tr key={i}>
                      <td className="nome" data-label="Plano de contas">
                        <select value={it.plano_conta_id} onChange={(e) => setEdit({ ...edit, itens: edit.itens.map((x, j) => (j === i ? { ...x, plano_conta_id: e.target.value } : x)) })} aria-label={`Plano de contas da linha ${i + 1}`}>
                          <option value="">Escolha</option>
                          {planos.map((p) => (
                            <option key={p.id} value={p.id}>
                              {p.codigo} - {p.nome}
                            </option>
                          ))}
                        </select>
                      </td>
                      <td data-label="Centro de custo">
                        <select value={it.centro_custo_id} onChange={(e) => setEdit({ ...edit, itens: edit.itens.map((x, j) => (j === i ? { ...x, centro_custo_id: e.target.value } : x)) })} aria-label={`Centro de custo da linha ${i + 1}`}>
                          <option value="">Nenhum</option>
                          {(centros.data ?? []).map((c) => (
                            <option key={c.id} value={c.id}>
                              {c.nome}
                            </option>
                          ))}
                        </select>
                      </td>
                      <td data-label="%">
                        <input inputMode="decimal" style={{ textAlign: "right" }} value={it.percentual} onChange={(e) => setEdit({ ...edit, itens: edit.itens.map((x, j) => (j === i ? { ...x, percentual: e.target.value } : x)) })} aria-label={`Porcentagem da linha ${i + 1}`} />
                      </td>
                      <td>
                        <button className="icon-btn" onClick={() => setEdit({ ...edit, itens: edit.itens.filter((_, j) => j !== i) })} aria-label={`Remover linha ${i + 1}`}>
                          <Trash className="ic" />
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table></TabelaResponsiva>
            </div>
            {erros.itens && <small className="err">{erros.itens}</small>}
            <div className="addrow" style={{ justifyContent: "space-between" }}>
              <button className="btn" onClick={() => setEdit({ ...edit, itens: [...edit.itens, { plano_conta_id: "", centro_custo_id: "", percentual: soma < 100 ? n4(100 - soma) : "" }] })}>
                <Plus className="ic" />
                Adicionar plano de contas
              </button>
              <span className="num">
                Total rateado <b>{n4(soma)}%</b> · Restante <b className={Math.abs(100 - soma) > 0.0001 ? "fin-neg" : ""}>{n4(100 - soma)}%</b>
              </span>
            </div>
          </>
        )}
      </Modal>
      {node}
    </div>
  );
}

// ---------- Modelos de e-mail ----------
const MODELO_NOME: Record<string, string> = { boleto: "Boleto bancário", link_pagamento: "Link de pagamento", pix: "Pix (copia e cola)" };

function Emails() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const lista = useQuery({ queryKey: ["fin-modelos-email"], queryFn: () => api.call(api.client.GET("/financeiro/modelos-email")) });
  const [edit, setEdit] = useState<Schemas["FinModeloEmail"] | null>(null);
  const salvar = async () => {
    if (!edit) return;
    try {
      await api.call(api.client.PUT("/financeiro/modelos-email/{modelo}", { params: { path: { modelo: edit.modelo } }, body: { assunto: edit.assunto, corpo: edit.corpo, versao: edit.atualizado_em } }));
      qc.invalidateQueries({ queryKey: ["fin-modelos-email"] });
      toast("Modelo salvo");
      setEdit(null);
    } catch (e) {
      toast(msgErroSimples(e), "erro", acaoDoConflito(e));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-84: o duplo clique em «Salvar» não manda dois pedidos
  return (
    <div className="fsec">
      <Cabecalho titulo="Modelos de e-mail" texto="Modelos de fábrica que você só edita. O Pix usa o seu texto no envio por e-mail do copia e cola (use [pix] onde o código deve entrar). O boleto e o link de pagamento usam os deles quando o envio por e-mail e WhatsApp chegar (depende do envio de mensagens)." />
      <CorpoDaLista
        q={lista}
        oque="os modelos de e-mail"
      >
        <TabelaResponsiva rotulo="Modelos de e-mail" semEnvoltorioDesktop><table>
          <thead>
            <tr>
              <th>Modelo</th>
              <th>Assunto</th>
              <ThAcoes />
            </tr>
          </thead>
          <tbody>
            {(lista.data ?? []).map((m) => (
              <tr key={m.modelo}>
                <td>
                  <b>{MODELO_NOME[m.modelo]}</b>
                </td>
                <td>{m.assunto}</td>
                <td className="r">
                  {can("financeiro.auxiliares.editar") && (
                    <button className="icon-btn" aria-label={`Editar ${MODELO_NOME[m.modelo]}`} onClick={() => setEdit(m)}>
                      <PencilSimple className="ic" />
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table></TabelaResponsiva>
      </CorpoDaLista>
      <Modal
        open={!!edit}
        wide
        onClose={() => setEdit(null)}
        title={edit ? `Modelo: ${MODELO_NOME[edit.modelo]}` : ""}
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
        {edit && (
          <div className="fgrid g2">
            <Field label="Assunto" span={2}>
              <Input value={edit.assunto} onChange={(e) => setEdit({ ...edit, assunto: e.target.value })} />
            </Field>
            <Field label="Texto" span={2} hint={edit.modelo === "pix" ? "Variáveis: [codigo], [cliente], [valor], [vencimento], [empresa], [pix]" : "Variáveis: [codigo], [cliente], [valor], [vencimento], [empresa], [link]"}>
              <textarea rows={9} value={edit.corpo} onChange={(e) => setEdit({ ...edit, corpo: e.target.value })} style={{ width: "100%", padding: 10, border: "1px solid var(--border-strong)", borderRadius: "var(--radius)", font: "inherit", background: "var(--surface)", color: "var(--text)" }} />
            </Field>
          </div>
        )}
      </Modal>
    </div>
  );
}

// ---------- Configurações ----------
function Configuracoes() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const cfg = useQuery({ queryKey: ["fin-config"], queryFn: () => api.call(api.client.GET("/financeiro/configuracoes")) });
  const [texto, setTexto] = useState("");
  const [versao, setVersao] = useState<string>();
  const [alterado, setAlterado] = useState(false);
  const [ultimo, setUltimo] = useState("");
  const [erro, setErro] = useState("");
  const numeroAlterado = (base: Schemas["FinNumeracao"] | undefined): boolean => !!base && (Number(ultimo) || 0) !== base.lancamentos;
  const num = useQuery({ refetchOnWindowFocus: (query) => !numeroAlterado(query.state.data), queryKey: ["fin-numeracao"], queryFn: () => api.call(api.client.GET("/financeiro/numeracao")) });
  useEffect(() => {
    if (cfg.data && !alterado) {
      setTexto(cfg.data.texto_fatura);
      setVersao(cfg.data.atualizado_em);
    }
  }, [cfg.data, alterado]);
  useEffect(() => setUltimo(String(num.data?.lancamentos ?? "")), [num.data]);
  const salvar = async () => {
    if (!versao) return;
    setErro("");
    try {
      if (numeroAlterado(num.data)) {
        const atual = await api.call(api.client.PUT("/financeiro/numeracao", { body: { versao: num.data?.atualizado_em, lancamentos: Number(ultimo) || 0 } }));
        qc.setQueryData(["fin-numeracao"], atual);
      }
      const salvo = await api.call(api.client.PUT("/financeiro/configuracoes", { body: { texto_fatura: texto, versao } }));
      qc.setQueryData(["fin-config"], salvo);
      setAlterado(false);
      qc.invalidateQueries({ queryKey: ["fin-config"] });
      qc.invalidateQueries({ queryKey: ["fin-numeracao"] });
      toast("Configurações salvas");
    } catch (e) {
      const acao = acaoDoConflito(e, async () => {
        await Promise.all([cfg.refetch(), num.refetch()]);
        setAlterado(false);
      });
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else setErro(Object.values(errosDe(e))[0] ?? "");
    }
  };
  const proximo = (Number(ultimo) || 0) + 1;
  // UX-26: sem isto o número e o texto das faturas abriam vazios, como se não houvesse configuração.
  const falhou = erroDoDetalhe(cfg) ? cfg : erroDoDetalhe(num) ? num : null;
  const cabecalho = <Cabecalho titulo="Configurações financeiras" texto="O último número de cada registro vale só para a loja atual." />;
  if (falhou)
    return (
      <div className="fsec">
        {cabecalho}
        <ErroCarregar q={falhou} oque="as configurações financeiras" />
      </div>
    );
  return (
    <div className="fsec">
      {cabecalho}
      <div className="cfg-row">
        <div>
          <b>Lançamentos financeiros</b>
          <small>Código das contas a pagar e a receber (compartilham a mesma numeração)</small>
        </div>
        <input value={ultimo} onChange={(e) => setUltimo(e.target.value)} inputMode="numeric" style={{ width: 110, height: 32, textAlign: "right" }} aria-label="Último número usado" disabled={!can("financeiro.auxiliares.editar")} />
        <small className="muted">Próximo · {proximo}</small>
      </div>
      <div className="fgrid g2" style={{ marginTop: 12 }}>
        <Field label="Texto padrão das faturas" span={2} hint="Observações impressas nas faturas. Vazio = sem texto padrão">
          <textarea rows={4} value={texto} onChange={(e) => { setAlterado(true); setTexto(e.target.value); }} disabled={!can("financeiro.auxiliares.editar")} style={{ width: "100%", padding: 10, border: "1px solid var(--border-strong)", borderRadius: "var(--radius)", font: "inherit", background: "var(--surface)", color: "var(--text)" }} />
        </Field>
      </div>
      {erro && <small className="err">{erro}</small>}
      {can("financeiro.auxiliares.editar") && (
        <div className="savebar">
          <button className="btn primary" onClick={salvar} disabled={!versao} data-testid="salvar-config-fin">
            Salvar configurações
          </button>
        </div>
      )}
    </div>
  );
}
