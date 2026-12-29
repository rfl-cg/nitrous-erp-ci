import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import type { Schemas } from "@nitrous/api-client";
import { PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, type ReactNode } from "react";
import { VistaPorModo, useEstadoDaTela } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { api } from "../../lib/session";
import { Empty, Field, Input, InputInteiro, Modal, Select, Spinner, Switch, Tabs, ThAcoes } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { CamposExtras } from "../cadastros/Auxiliares";
import { CentrosCusto } from "../comum/CentrosCusto";
import { CampoCor, CampoNome, colunaEdicao, GruposBloqueados, SituacoesAuxiliar, type ModuloSituacoes } from "../situacoes/SituacoesAuxiliar";
import { BancoApiSecao } from "./BancoApiSecao";
import { BoletoConfigForm } from "./BoletoConfig";
import { FinTabs, n4, OQUE, useFinSituacoes } from "./comum";
import { FUSO_BRASILIA, fmtMesAno } from "../../lib/datas";
import { parseNum } from "../../lib/numeros";
import { CampoBusca } from "../../ui/CampoBusca";
import { SelectBusca } from "../../ui/SelectBusca";
import {
  ABAS_FIN_AUX,
  DISP_ROTULO,
  INTEGRACAO_CONTA,
  MODALIDADES_FORMA,
  MODELO_EMAIL_NOME,
  SIM_NAO_OPT,
  TIPO_DRE_ROTULO,
  useCategoriasDRE,
  useConfigFinAux,
  useContasBancarias,
  useDreResumoPlano,
  useEmailsAux,
  useFormasPagamento,
  usePlanoContas,
  useRateiosAux,
  type AbaFinAux,
} from "./auxiliares-regras";

const AuxiliaresCelular = lazy(() => import("./celular/AuxiliaresCelular"));

export function FinanceiroAuxiliares() {
  return <VistaPorModo celular={<AuxiliaresCelular />} mesa={<FinanceiroAuxiliaresMesa />} />;
}

function FinanceiroAuxiliaresMesa() {
  const nav = useNavigate();
  const [aba, setAba] = useEstadoDaTela<AbaFinAux>("fin-aux:aba", () => (new URLSearchParams(location.search).get("aba") as AbaFinAux) || "contas");
  const trocar = (v: AbaFinAux) => (v === "conciliacao" ? nav({ to: "/financeiro/conciliacao" }) : setAba(v));
  return (
    <>
      <div className="page-head fin-cab reveal" data-m14={useModoUI() === "desktop" ? undefined : ""}>
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Contas, plano e categorias</h1>
        </div>
      </div>
      <FinTabs />
      {/* a conciliação é outra tela: as setas passam por ela sem abrir */}
      <Tabs items={ABAS_FIN_AUX} value={aba} onChange={trocar} soFoco={["conciliacao"]} />
      {aba === "plano" && <PlanoEDre />}
      {aba === "dre" && <CategoriasDRE />}
      {aba === "contas" && <ContasBancarias />}
      {aba === "formas" && <Formas />}
      {aba === "situacoes" && <Situacoes />}
      {aba === "centros" && (
        <CentrosCusto
          perm="financeiro.auxiliares"
          testidNome="centro-nome"
          cabecalho={<Cabecalho titulo="Centros de custo" texto="Departamentos ou projetos usados para agrupar receitas e despesas e analisar o resultado de cada área do negócio. São os mesmos de compras e vendas." />}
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
  const { podeVerDre, dre, trecho } = useDreResumoPlano();
  return (
    <div className={podeVerDre ? "fin-plano-dre" : undefined}>
      <PlanoContas />
      {podeVerDre && (
        <section className="fsec fin-plano-dre-resumo" aria-label="Resumo da DRE">
          <Cabecalho titulo="DRE" texto={fmtMesAno(new Date(), FUSO_BRASILIA)} acao={<Link to="/financeiro/dre" className="btn">Abrir DRE</Link>} />
          {dre.isLoading ? (
            <Spinner />
          ) : dre.isError ? (
            <p role="status">Não foi possível carregar a DRE do mês.</p>
          ) : (
            trecho.length > 0 && (
              <dl>
                {trecho.map((linha) => (
                  <div key={linha.id ?? linha.nome} className={/^pró-labore/i.test(linha.nome) ? "fin-indicador-prolabore" : linha.tipo === "totalizador" ? "fin-plano-dre-total" : undefined}>
                    <dt>
                      {linha.tipo === "totalizador" ? "= " : linha.tipo === "despesa" ? "− " : ""}
                      {linha.nome}
                    </dt>
                    <dd className="num">{brl(linha.total)}</dd>
                  </div>
                ))}
              </dl>
            )
          )}
        </section>
      )}
    </div>
  );
}

// ---------- Plano de contas ----------
function PlanoContas() {
  const st = usePlanoContas(false);
  return (
    <div className="fsec">
      <Cabecalho
        titulo="Plano de contas"
        texto="As categorias que classificam cada receita e despesa, organizadas por classificação e agrupadas em contas mãe."
        acao={st.can("financeiro.auxiliares.criar") && <BtnNovo onClick={() => st.setEdit({ mae: st.maes[0]?.id ?? "", nome: "", ativo: true })} testid="nova-conta-plano">Nova conta do plano</BtnNovo>}
      />
      <div className="toolbar" style={{ marginBottom: 10 }}>
        <CampoBusca
          valor={st.q}
          aoMudar={st.setQ}
          rotulo="Buscar conta do plano"
          placeholder="Buscar por nome ou código"
          sugestoes={{
            buscar: async (t) => st.contasCom(t),
            linha: (p) => ({ titulo: p.nome, detalhe: p.codigo }),
            abrir: (p) => (st.can("financeiro.auxiliares.editar") ? st.setEdit({ id: p.id, versao: p.atualizado_em, mae: p.parent_id ?? "", nome: p.nome, ativo: p.ativo }) : st.setQ(p.nome)),
          }}
        />
      </div>
      <CorpoDaLista q={st.lista} oque="o plano de contas">
        <TabelaResponsiva
          rotulo="Plano de contas"
          semEnvoltorioDesktop
          colunas={[
            { id: "0", label: "Classificação", prioridade: 1 },
            { id: "1", label: "Nome", prioridade: 1, principal: true },
            { id: "2", label: "Movimentação", prioridade: 2 },
            { id: "3", label: "Grupo do DRE", prioridade: 2 },
            { id: "4", label: "", prioridade: 1 },
          ]}
        >
          <table className="fin-tree">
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
              {st.visiveis.map((p) => (
                <tr key={p.id} className={p.nome === "Pró-labore" ? "filha fin-indicador-prolabore" : p.nivel === 1 ? "grupo" : p.nivel === 2 ? "mae" : "filha"} style={!p.ativo ? { opacity: 0.55 } : undefined}>
                  <td className="mono">{p.codigo}</td>
                  <td>
                    {p.nome}
                    {!p.ativo && <span className="pill-t">Inativa</span>}
                  </td>
                  <td>{p.nivel === 3 ? <span className={`status ${p.movimentacao === "pagamento" ? "sit-vermelho" : "sit-verde"}`}>{p.movimentacao === "pagamento" ? "Pagamentos" : "Recebimentos"}</span> : ""}</td>
                  <td>{p.nivel === 3 ? p.categoria_dre || <span className="muted">Não mostrar no DRE</span> : <span className="muted">—</span>}</td>
                  <td className="r">
                    {st.can("financeiro.auxiliares.editar") && (
                      <button className="icon-btn" aria-label={`Editar ${p.nome}`} onClick={() => st.setEdit({ id: p.id, versao: p.atualizado_em, mae: p.parent_id ?? "", nome: p.nome, ativo: p.ativo })}>
                        <PencilSimple className="ic" />
                      </button>
                    )}
                    {st.can("financeiro.auxiliares.excluir") && p.nivel === 3 && !p.sistema && (
                      <button className="icon-btn rm" aria-label={`Excluir ${p.nome}`} onClick={() => void st.excluir(p)}>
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
        open={!!st.edit}
        onClose={() => st.setEdit(null)}
        title={st.edit?.id ? "Editar conta" : "Nova conta"}
        footer={
          <>
            <button className="btn ghost" onClick={() => st.setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={st.executar} disabled={st.ocupado} aria-busy={st.ocupado} data-testid="salvar-conta-plano">
              {st.edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        {st.edit && (
          <div className="fgrid g2">
            {!st.edit.id && (
              <Field label="Conta mãe" req span={2} error={st.erros.conta_mae_id} hint="A conta fica abaixo da conta mãe e classifica pagamentos ou recebimentos">
                <Select value={st.edit.mae} onChange={(e) => st.setEdit({ ...st.edit!, mae: e.target.value })} options={st.maes.map((m) => ({ value: m.id, label: `${m.codigo} - ${m.nome}` }))} />
              </Field>
            )}
            <Field label="Nome" req span={2} error={st.erros.nome}>
              <Input value={st.edit.nome} onChange={(e) => st.setEdit({ ...st.edit!, nome: e.target.value })} data-testid="conta-plano-nome" />
            </Field>
            <Field label="Ativa">
              <Switch checked={st.edit.ativo} onChange={(v) => st.setEdit({ ...st.edit!, ativo: v })} label="Ativa" />
            </Field>
          </div>
        )}
      </Modal>
      {st.confirmNode}
    </div>
  );
}

// ---------- Categorias da DRE ----------
function CategoriasDRE() {
  const st = useCategoriasDRE(false);
  return (
    <div className="fsec">
      <Cabecalho
        titulo="Categorias DRE"
        texto="Grupos e subcategorias que montam as linhas da DRE gerencial, na ordem desta lista. Arraste para reordenar."
        acao={st.can("financeiro.auxiliares.criar") && <BtnNovo onClick={() => st.setEdit({ nome: "", tipo: "despesa", ativo: true, conta_ids: [] })}>Nova categoria DRE</BtnNovo>}
      />
      <CorpoDaLista q={st.lista} oque="as categorias do DRE">
        <TabelaResponsiva rotulo="Categorias DRE" semEnvoltorioDesktop>
          <table className="fin-tree">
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
              {st.itens.map((c) => (
                <tr key={c.id} {...st.props(c.id)} className={`${st.props(c.id).className} ${c.parent_id ? "filha" : "grupo"}`}>
                  <td className="handle">{st.controles(c.id, c.nome)}</td>
                  <td>
                    {c.nome}
                    {c.padrao && <span className="pill-t">Padrão</span>}
                    {!c.ativo && <span className="pill-t">Inativa</span>}
                  </td>
                  <td>{TIPO_DRE_ROTULO[c.tipo]}</td>
                  <td className="muted">{c.contas.length ? c.contas.map((x) => `${x.codigo} ${x.nome}`).join(", ") : "—"}</td>
                  <td className="r">
                    {st.can("financeiro.auxiliares.editar") && (
                      <button
                        className="icon-btn"
                        aria-label={`Editar ${c.nome}`}
                        onClick={() => st.setEdit({ id: c.id, versao: c.atualizado_em, parent_id: c.parent_id ?? undefined, nome: c.nome, tipo: c.tipo, ativo: c.ativo, conta_ids: c.contas.map((x) => x.id) })}
                      >
                        <PencilSimple className="ic" />
                      </button>
                    )}
                    {st.can("financeiro.auxiliares.excluir") && !c.padrao && (
                      <button className="icon-btn rm" aria-label={`Excluir ${c.nome}`} onClick={() => void st.excluir(c)}>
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
        open={!!st.edit}
        wide
        onClose={() => st.setEdit(null)}
        title={st.edit?.id ? "Editar categoria DRE" : "Nova categoria DRE"}
        footer={
          <>
            <button className="btn ghost" onClick={() => st.setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={st.executar} disabled={st.ocupado} aria-busy={st.ocupado}>
              {st.edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        <ErroApoio consultas={[[st.plano, OQUE.plano]]} />
        {st.edit && (
          <>
            <div className="fgrid g2">
              <Field label="Grupo" hint="Sem grupo, a categoria é uma linha principal da DRE" error={st.erros.parent_id}>
                <Select
                  value={st.edit.parent_id ?? ""}
                  onChange={(e) => st.setEdit({ ...st.edit!, parent_id: e.target.value || undefined })}
                  placeholder="Nenhum"
                  options={st.grupos.filter((g) => g.id !== st.edit!.id).map((g) => ({ value: g.id, label: `${TIPO_DRE_ROTULO[g.tipo].slice(0, 3)} ${g.nome}` }))}
                />
              </Field>
              <Field label="Tipo" req hint="Receita soma, despesa subtrai, totalizador acumula" error={st.erros.tipo}>
                <Select value={st.edit.tipo} onChange={(e) => st.setEdit({ ...st.edit!, tipo: e.target.value as never, conta_ids: [] })} options={Object.entries(TIPO_DRE_ROTULO).map(([value, label]) => ({ value, label }))} />
              </Field>
              <Field label="Nome" req span={2} error={st.erros.nome}>
                <Input value={st.edit.nome} onChange={(e) => st.setEdit({ ...st.edit!, nome: e.target.value })} />
              </Field>
              <Field label="Ativa" hint="Inativa é ocultada do relatório, mantendo as contas">
                <Switch checked={st.edit.ativo ?? true} onChange={(v) => st.setEdit({ ...st.edit!, ativo: v })} label="Ativa" />
              </Field>
            </div>
            {st.edit.tipo !== "totalizador" && (
              <>
                <h3 style={{ margin: "16px 0 6px", fontSize: 13.5 }}>Vincule as contas do plano de contas</h3>
                <p className="muted" style={{ margin: "0 0 8px", fontSize: 12.5 }}>
                  Os lançamentos dessas contas são somados nesta linha da DRE. Uma conta só pode estar em uma categoria. {st.erros.conta_ids}
                </p>
                <div className="toggles" style={{ maxHeight: 220, overflow: "auto", margin: 0 }}>
                  {st.contasPossiveis.map((p) => (
                    <label key={p.id}>
                      <input
                        type="checkbox"
                        checked={st.edit!.conta_ids.includes(p.id)}
                        onChange={(e) => st.setEdit({ ...st.edit!, conta_ids: e.target.checked ? [...st.edit!.conta_ids, p.id] : st.edit!.conta_ids.filter((x) => x !== p.id) })}
                      />
                      {p.codigo} {p.nome}
                      {p.categoria_dre && p.categoria_dre_id !== st.edit!.id && <small className="muted"> (hoje em {p.categoria_dre})</small>}
                    </label>
                  ))}
                </div>
              </>
            )}
          </>
        )}
      </Modal>
      {st.confirmNode}
    </div>
  );
}

// ---------- Contas bancárias ----------
function ContasBancarias() {
  const st = useContasBancarias(false);
  const d = st.lista.data;
  return (
    <div className="fsec">
      <Cabecalho
        titulo="Contas bancárias"
        texto="Onde o dinheiro entra e sai. Importe o extrato em .OFX para conciliar."
        acao={
          <>
            {st.can("financeiro.baixar") && (
              <Link to="/financeiro/conciliacao" search={{ importar: "1" } as never} className="btn" data-testid="importar-extrato-conta">
                Importar extrato bancário
              </Link>
            )}
            {st.can("financeiro.auxiliares.criar") && <BtnNovo onClick={st.abrirNova} testid="nova-conta">Nova conta bancária</BtnNovo>}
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
      <CorpoDaLista q={st.lista} oque="as contas bancárias">
        <TabelaResponsiva rotulo="Contas bancárias" semEnvoltorioDesktop>
          <table>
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
                  <td>{INTEGRACAO_CONTA[c.integracao]}</td>
                  <td className="mono" data-testid="conta-pix">{c.pix_chave || c.pix_chave_mascarada || <span className="muted">—</span>}</td>
                  <td className="r">
                    {st.can("financeiro.auxiliares.editar") && (
                      <button className="icon-btn" aria-label={`Editar ${c.nome}`} onClick={() => st.abrirEdicao(c)}>
                        <PencilSimple className="ic" />
                      </button>
                    )}
                    {st.can("financeiro.auxiliares.excluir") && (
                      <button className="icon-btn rm" aria-label={`Excluir ${c.nome}`} onClick={() => void st.excluir(c)}>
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
        open={!!st.edit}
        wide
        onClose={() => st.setEdit(null)}
        title={st.edit?.id ? "Editar conta bancária" : "Nova conta bancária"}
        footer={
          <>
            <button className="btn ghost" onClick={() => st.setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={st.executar} disabled={st.ocupado} aria-busy={st.ocupado} data-testid="salvar-conta">
              {st.edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        <ErroApoio consultas={[[st.lojas, OQUE.lojas]]} />
        {st.edit && (
          <>
            {st.erros._ && <div className="note warn">{st.erros._}</div>}
            <div className="fgrid g4">
              <Field label="Nome da conta" req span={2} error={st.erros.nome}>
                <Input value={st.edit.nome} onChange={(e) => st.setEdit({ ...st.edit!, nome: e.target.value })} data-testid="conta-nome" />
              </Field>
              <Field label="Banco">
                <Input value={st.edit.banco ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, banco: e.target.value })} />
              </Field>
              <Field label="Modalidade da conta">
                <Select value={st.edit.modalidade ?? "pj"} onChange={(e) => st.setEdit({ ...st.edit!, modalidade: e.target.value as never })} options={[{ value: "pj", label: "Conta empresarial (PJ)" }, { value: "pf", label: "Pessoa física (PF)" }]} />
              </Field>
              <Field label="Agência">
                <Input value={st.edit.agencia ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, agencia: e.target.value })} placeholder="0000" />
              </Field>
              <Field label="Conta (com dígito)">
                <Input value={st.edit.conta ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, conta: e.target.value })} placeholder="0000000-0" />
              </Field>
              <Field label="Código contábil">
                <Input value={st.edit.codigo_contabil ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, codigo_contabil: e.target.value })} />
              </Field>
              <Field label="Saldo inicial (R$)" error={st.erros.saldo_inicial}>
                <Input inputMode="decimal" value={st.edit.saldo_inicial} onChange={(e) => st.setEdit({ ...st.edit!, saldo_inicial: e.target.value })} placeholder="0,00" />
              </Field>
              <Field label="Importação do extrato" span={2}>
                <Select
                  value={st.edit.integracao ?? "ofx"}
                  onChange={(e) => st.setEdit({ ...st.edit!, integracao: e.target.value as never })}
                  options={[
                    { value: "ofx", label: "Importar extrato manualmente (.OFX)" },
                    { value: "open_finance", label: "Integrar automaticamente (Open Finance)" },
                    { value: "nenhuma", label: "Cadastrar sem extrato" },
                  ]}
                />
              </Field>
              <Field label="Tipo da chave Pix">
                <Select
                  value={st.edit.pix_tipo ?? ""}
                  onChange={(e) => st.setEdit({ ...st.edit!, pix_tipo: (e.target.value || undefined) as never })}
                  placeholder="Sem chave"
                  options={[
                    { value: "cpf", label: "CPF" },
                    { value: "cnpj", label: "CNPJ" },
                    { value: "email", label: "E-mail" },
                    { value: "telefone", label: "Telefone" },
                    { value: "aleatoria", label: "Aleatória" },
                  ]}
                />
              </Field>
              <Field label="Chave Pix" error={st.erros.pix_chave ?? st.erros.pix_tipo}>
                <Input value={st.edit.pix_chave ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, pix_chave: e.target.value })} />
              </Field>
            </div>
            {st.edit.id && st.can("financeiro.bancos.api.ver|financeiro.bancos.api.configurar") && <BancoApiSecao contaId={st.edit.id} bancoNome={st.edit.banco} />}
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
                  <input type="checkbox" checked={!!st.edit![k]} onChange={(e) => st.setEdit({ ...st.edit!, [k]: e.target.checked })} />
                  <span>
                    {nome}
                    <small className="muted" style={{ display: "block" }}>{ajuda}</small>
                  </span>
                </label>
              ))}
            </div>
            <h3 style={{ margin: "16px 0 6px", fontSize: 13.5 }}>Lojas onde esta conta fica disponível</h3>
            <div className="toggles" style={{ margin: 0 }}>
              {(st.lojas.data ?? []).map((l) => (
                <label key={l.id}>
                  <input
                    type="checkbox"
                    checked={(st.edit!.loja_ids ?? []).includes(l.id)}
                    onChange={(e) => st.setEdit({ ...st.edit!, loja_ids: e.target.checked ? [...(st.edit!.loja_ids ?? []), l.id] : (st.edit!.loja_ids ?? []).filter((x) => x !== l.id) })}
                  />
                  {l.nome}
                </label>
              ))}
            </div>
            {st.edit.id && (
              <label className="fin-bool" style={{ marginTop: 12 }}>
                <label>
                  <input type="checkbox" checked={st.edit.ativo ?? true} onChange={(e) => st.setEdit({ ...st.edit!, ativo: e.target.checked })} />
                  Conta ativa
                </label>
              </label>
            )}
          </>
        )}
      </Modal>
      {st.confirmNode}
    </div>
  );
}

// ---------- Formas de pagamento ----------
function Formas() {
  const st = useFormasPagamento(false);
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
        texto="Entrada e saída de dinheiro: conta bancária de destino, quitação automática e número de parcelas. A modalidade é o tipo da forma."
        acao={st.can("financeiro.auxiliares.criar") && <BtnNovo onClick={st.abrirNova} testid="nova-forma">Nova forma de pagamento</BtnNovo>}
      />
      <CorpoDaLista q={st.lista} oque="as formas de pagamento">
        <TabelaResponsiva
          rotulo="Formas de pagamento"
          semEnvoltorioDesktop
          colunas={[
            { id: "0", label: "Forma de pagamento", prioridade: 1 },
            { id: "1", label: "Modalidade", prioridade: 1 },
            { id: "2", label: "Conta bancária", prioridade: 2 },
            { id: "3", label: "Disponível em", prioridade: 2 },
            { id: "4", label: "Parcelas", prioridade: 1 },
            { id: "5", label: "", prioridade: 1 },
          ]}
        >
          <table>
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
              {(st.lista.data ?? []).map((f) => (
                <tr key={f.id} style={!f.ativo ? { opacity: 0.55 } : undefined} data-testid="linha-forma">
                  <td>
                    <b>{f.nome}</b>
                    {f.confirmacao_automatica === "sempre" && <span className="pill-t">Confirmação automática</span>}
                    {!f.ativo && <span className="pill-t">Inativa</span>}
                  </td>
                  <td>{MODALIDADES_FORMA.find((m) => m.value === f.tipo)?.label ?? (f.tipo === "vale" ? "Vale-compra" : f.tipo)}</td>
                  <td>{f.conta_bancaria_nome || <span className="muted">—</span>}</td>
                  <td>{DISP[f.disponivel_em]}</td>
                  <td className="num" style={{ whiteSpace: "normal" }}>
                    <span style={{ whiteSpace: "nowrap" }}>até {f.max_parcelas} vezes ·</span> <span style={{ whiteSpace: "nowrap" }}>{f.intervalo_dias} dias</span>
                  </td>
                  <td className="r">
                    {st.can("financeiro.auxiliares.editar") && (
                      <button className="icon-btn" aria-label={`Editar ${f.nome}`} onClick={() => st.abrirEdicao(f)}>
                        <PencilSimple className="ic" />
                      </button>
                    )}
                    {st.can("financeiro.auxiliares.excluir") && (
                      <button className="icon-btn rm" aria-label={`Excluir ${f.nome}`} onClick={() => void st.excluir(f)}>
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
        open={!!st.edit}
        wide
        onClose={() => st.setEdit(null)}
        title={st.edit?.id ? "Editar forma de pagamento" : "Nova forma de pagamento"}
        footer={
          <>
            <button className="btn ghost" onClick={() => st.setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={st.executar} disabled={st.ocupado} aria-busy={st.ocupado} data-testid="salvar-forma">
              {st.edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        <ErroApoio consultas={[[st.contas, OQUE.contas]]} />
        {st.edit && (
          <>
            {st.erros._ && <div className="note warn">{st.erros._}</div>}
            <div className="fgrid g4">
              <Field label="Nome" req span={2} error={st.erros.nome}>
                <Input value={st.edit.nome} onChange={(e) => st.setEdit({ ...st.edit!, nome: e.target.value })} data-testid="forma-nome" />
              </Field>
              <Field label="Modalidade" req error={st.erros.tipo} hint="Dinheiro, cartão, boleto, Pix…">
                <Select value={st.edit.tipo} onChange={(e) => st.setEdit({ ...st.edit!, tipo: e.target.value as never })} options={st.edit.tipo === "vale" ? [{ value: "vale", label: "Vale-compra" }, ...MODALIDADES_FORMA] : MODALIDADES_FORMA} />
              </Field>
              <Field label="Conta bancária" error={st.erros.conta_bancaria_id} hint="Destino do dinheiro (recebimento) ou origem (pagamento)">
                <Select value={st.edit.conta_bancaria_id ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, conta_bancaria_id: e.target.value || undefined })} placeholder="Nenhuma" options={(st.contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
              </Field>
              <Field label="Disponível em">
                <Select value={st.edit.disponivel_em ?? "pagar_receber"} onChange={(e) => st.setEdit({ ...st.edit!, disponivel_em: e.target.value as never })} options={[{ value: "pagar_receber", label: "Contas a pagar e receber" }, { value: "pagar", label: "Só contas a pagar" }, { value: "receber", label: "Só contas a receber" }]} />
              </Field>
              <Field label="Confirmação automática" hint="Sempre = o lançamento é criado já baixado">
                <Select value={st.edit.confirmacao_automatica ?? "nunca"} onChange={(e) => st.setEdit({ ...st.edit!, confirmacao_automatica: e.target.value as never })} options={[{ value: "nunca", label: "Nunca confirmar automático" }, { value: "sempre", label: "Sempre confirmar automático" }]} />
              </Field>
              {/* UX-21b: limites e padrões iguais aos da API (FinFormaPagamentoInput em financeiro/auxiliares.go). */}
              <Field label="Nº máximo de parcelas" error={st.erros.max_parcelas} hint="0 = 12">
                <InputInteiro min={0} max={120} vazio={0} value={st.edit.max_parcelas} onChange={(n) => st.setEdit({ ...st.edit!, max_parcelas: n ?? 0 })} data-testid="forma-max-parcelas" />
              </Field>
              <Field label="Intervalo entre parcelas (dias)" error={st.erros.intervalo_dias} hint="0 = 30">
                <InputInteiro min={0} max={365} vazio={0} value={st.edit.intervalo_dias} onChange={(n) => st.setEdit({ ...st.edit!, intervalo_dias: n ?? 0 })} data-testid="forma-intervalo-dias" />
              </Field>
              <Field label="1ª parcela (dias)" error={st.erros.prazo_primeira_dias}>
                <InputInteiro min={0} max={365} vazio={0} value={st.edit.prazo_primeira_dias} onChange={(n) => st.setEdit({ ...st.edit!, prazo_primeira_dias: n ?? 0 })} data-testid="forma-prazo-primeira" />
              </Field>
              <Field label="Taxa do banco (R$)" error={st.erros.taxa_banco}>
                <Input inputMode="decimal" value={st.edit.taxa_banco ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, taxa_banco: e.target.value })} placeholder="0,00" />
              </Field>
              <Field label="Taxa da operadora (%)" error={st.erros.taxa_operadora}>
                <Input inputMode="decimal" value={st.edit.taxa_operadora ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, taxa_operadora: e.target.value })} placeholder="0,00" />
              </Field>
              <Field label="Multa por atraso (%)" error={st.erros.juros_multa_pct}>
                <Input inputMode="decimal" value={st.edit.juros_multa_pct ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, juros_multa_pct: e.target.value })} placeholder="0,00" />
              </Field>
              <Field label="Juros de mora (%)" error={st.erros.juros_mora_pct}>
                <Input inputMode="decimal" value={st.edit.juros_mora_pct ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, juros_mora_pct: e.target.value })} placeholder="0,00" />
              </Field>
            </div>
            <div className="fin-bool" style={{ marginTop: 12 }}>
              <label>
                <input type="checkbox" checked={!!st.edit.emite_boleto} onChange={(e) => st.setEdit({ ...st.edit!, emite_boleto: e.target.checked })} disabled={st.edit.tipo !== "boleto"} />
                Emitir boletos (só modalidade Boleto)
              </label>
              <label>
                <input type="checkbox" checked={st.edit.ativo ?? true} onChange={(e) => st.setEdit({ ...st.edit!, ativo: e.target.checked })} />
                Ativa
              </label>
            </div>
            {st.erros.emite_boleto && <small className="err">{st.erros.emite_boleto}</small>}
            {st.edit.id && st.edit.emite_boleto && <BoletoConfigForm formaId={st.edit.id} contaPadrao={st.edit.conta_bancaria_id} embutido />}
            {!st.edit.id && st.edit.emite_boleto && <p className="muted">Salve a forma para configurar o banco, a carteira e o convênio do boleto.</p>}
          </>
        )}
      </Modal>
      {st.confirmNode}
    </div>
  );
}

// ---------- Situações ----------
type SitEdit = Schemas["FinSituacaoInput"] & { id?: string };
const situacaoParaEditor = (s: Schemas["FinSituacao"]): SitEdit => ({ versao: s.atualizado_em, id: s.id, nome: s.nome, cor: s.cor, quitado: s.quitado, padrao: s.padrao, permite_edicao: s.permite_edicao, exibir_listagem: s.exibir_listagem, grupos_bloqueados: s.grupos_bloqueados });
const novaSituacao = (): SitEdit => ({ nome: "", cor: "cinza", quitado: false, padrao: false, permite_edicao: true, exibir_listagem: true, grupos_bloqueados: [] });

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
    cabecalho: { titulo: "Situações do lançamento", texto: "Cada receita ou despesa recebe uma situação, que define se ela está quitada ou pendente. Arraste as linhas para definir a ordem. Atrasado e Parcial não são situações: são calculados pelo vencimento e pelas baixas.", testidNova: "nova-situacao-fin" },
    colunas: [{ cab: "Lançamento", cel: (s) => (s.quitado ? "Quitado" : "Pendente") }, colunaEdicao("Bloqueia")],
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
        <Field label="Permite edição" hint="Se não, o lançamento nesta situação fica bloqueado">
          <Select value={edit.permite_edicao === false ? "0" : "1"} onChange={(e) => alterar({ ...edit, permite_edicao: e.target.value === "1" })} options={SIM_NAO_OPT} />
        </Field>
        <Field label="Exibir na listagem" hint="Se não, os lançamentos nesta situação não aparecem na lista">
          <Select value={edit.exibir_listagem === false ? "0" : "1"} onChange={(e) => alterar({ ...edit, exibir_listagem: e.target.value === "1" })} options={SIM_NAO_OPT} />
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
function Rateios() {
  const st = useRateiosAux(false);
  return (
    <div className="fsec">
      <Cabecalho
        titulo="Tabelas de rateio"
        texto="Modelos prontos para dividir uma receita ou despesa entre planos de contas e centros de custo no lançamento. A soma sempre fecha em 100%."
        acao={st.can("financeiro.auxiliares.criar") && <BtnNovo onClick={st.abrirNova} testid="nova-tabela-rateio">Nova tabela de rateio</BtnNovo>}
      />
      <CorpoDaLista
        q={st.lista}
        oque="as tabelas de rateio"
        vazio={(st.lista.data ?? []).length === 0 ? <Empty title="Nenhuma tabela de rateio cadastrada" text="Armazene uma divisão pronta de receitas e despesas entre planos de contas e centros de custo. No lançamento, basta selecionar a tabela." /> : null}
      >
        <TabelaResponsiva rotulo="Tabelas de rateio" semEnvoltorioDesktop>
          <table>
            <thead>
              <tr>
                <th>Nome</th>
                <th>Disponível em</th>
                <th>Divisão</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {(st.lista.data ?? []).map((t) => (
                <tr key={t.id} style={!t.ativo ? { opacity: 0.55 } : undefined}>
                  <td>
                    <b>{t.nome}</b>
                  </td>
                  <td>{DISP_ROTULO[t.disponivel_em]}</td>
                  <td className="muted">{t.itens.map((i) => `${i.plano_conta_nome} ${n4(parseNum(i.percentual))}%`).join(" · ")}</td>
                  <td className="r">
                    {st.can("financeiro.auxiliares.editar") && (
                      <button className="icon-btn" aria-label={`Editar ${t.nome}`} onClick={() => st.abrirEdicao(t)}>
                        <PencilSimple className="ic" />
                      </button>
                    )}
                    {st.can("financeiro.auxiliares.excluir") && (
                      <button className="icon-btn rm" aria-label={`Excluir ${t.nome}`} onClick={() => void st.excluir(t)}>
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
        open={!!st.edit}
        wide
        onClose={() => st.setEdit(null)}
        title={st.edit?.id ? "Editar tabela de rateio" : "Nova tabela de rateio"}
        footer={
          <>
            <button className="btn ghost" onClick={() => st.setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={st.executar} disabled={st.ocupado} aria-busy={st.ocupado} data-testid="salvar-tabela-rateio">
              {st.edit?.id ? "Atualizar" : "Cadastrar"}
            </button>
          </>
        }
      >
        <ErroApoio consultas={[[st.plano, OQUE.plano], [st.centros, OQUE.centros]]} />
        {st.edit && (
          <>
            <div className="fgrid g4">
              <Field label="Nome" req span={2} error={st.erros.nome}>
                <Input value={st.edit.nome} onChange={(e) => st.setEdit({ ...st.edit!, nome: e.target.value })} />
              </Field>
              <Field label="Disponível em" req hint="Alterar zera as contas do rateio">
                <Select
                  value={st.edit.disponivel_em}
                  onChange={(e) => st.setEdit({ ...st.edit!, disponivel_em: e.target.value as never, itens: st.edit!.itens.map((i) => ({ ...i, plano_conta_id: "" })) })}
                  options={[
                    { value: "pagar", label: "Contas a pagar" },
                    { value: "receber", label: "Contas a receber" },
                    { value: "pagar_receber", label: "Contas a pagar e receber" },
                  ]}
                />
              </Field>
              <Field label="Ativa">
                <Switch checked={st.edit.ativo} onChange={(v) => st.setEdit({ ...st.edit!, ativo: v })} label="Ativa" />
              </Field>
            </div>
            <div className="table-wrap fin-tabela-rateio" style={{ marginTop: 12 }}>
              <TabelaResponsiva rotulo="Itens do rateio" semEnvoltorioDesktop>
                <table className="linhas-cartoes">
                  <thead>
                    <tr>
                      <th>Plano de contas</th>
                      <th>Centro de custo</th>
                      <th className="r" style={{ width: 110 }}>%</th>
                      <ThAcoes style={{ width: 40 }} rotulo="Remover" />
                    </tr>
                  </thead>
                  <tbody>
                    {st.edit.itens.map((it, i) => (
                      <tr key={i}>
                        <td className="nome" data-label="Plano de contas">
                          <SelectBusca
                            value={it.plano_conta_id}
                            onChange={(e) => st.setEdit({ ...st.edit!, itens: st.edit!.itens.map((x, j) => (j === i ? { ...x, plano_conta_id: e.target.value } : x)) })}
                            aria-label={`Plano de contas da linha ${i + 1}`}
                            placeholder="Selecione"
                            options={st.planos.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))}
                          />
                        </td>
                        <td data-label="Centro de custo">
                          <select
                            value={it.centro_custo_id}
                            onChange={(e) => st.setEdit({ ...st.edit!, itens: st.edit!.itens.map((x, j) => (j === i ? { ...x, centro_custo_id: e.target.value } : x)) })}
                            aria-label={`Centro de custo da linha ${i + 1}`}
                          >
                            <option value="">Nenhum</option>
                            {(st.centros.data ?? []).map((c) => (
                              <option key={c.id} value={c.id}>
                                {c.nome}
                              </option>
                            ))}
                          </select>
                        </td>
                        <td data-label="%">
                          <input
                            inputMode="decimal"
                            style={{ textAlign: "right" }}
                            value={it.percentual}
                            onChange={(e) => st.setEdit({ ...st.edit!, itens: st.edit!.itens.map((x, j) => (j === i ? { ...x, percentual: e.target.value } : x)) })}
                            aria-label={`Porcentagem da linha ${i + 1}`}
                          />
                        </td>
                        <td>
                          <button className="icon-btn" onClick={() => st.setEdit({ ...st.edit!, itens: st.edit!.itens.filter((_, j) => j !== i) })} aria-label={`Remover linha ${i + 1}`}>
                            <Trash className="ic" />
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </TabelaResponsiva>
            </div>
            {st.erros.itens && <small className="err">{st.erros.itens}</small>}
            <div className="addrow" style={{ justifyContent: "space-between" }}>
              <button className="btn" onClick={() => st.setEdit({ ...st.edit!, itens: [...st.edit!.itens, { plano_conta_id: "", centro_custo_id: "", percentual: st.soma < 100 ? n4(100 - st.soma) : "" }] })}>
                <Plus className="ic" />
                Adicionar plano de contas
              </button>
              <span className="num">
                Total rateado <b>{n4(st.soma)}%</b> · Restante <b className={Math.abs(100 - st.soma) > 0.0001 ? "fin-neg" : ""}>{n4(100 - st.soma)}%</b>
              </span>
            </div>
          </>
        )}
      </Modal>
      {st.confirmNode}
    </div>
  );
}

// ---------- Modelos de e-mail ----------
function Emails() {
  const st = useEmailsAux();
  return (
    <div className="fsec">
      <Cabecalho
        titulo="Modelos de e-mail"
        texto="Modelos padrão, apenas editáveis. O Pix usa o seu texto no envio por e-mail do copia e cola (use [pix] onde o código deve ser inserido). O boleto e o link de pagamento usarão os seus textos quando o envio por e-mail e WhatsApp estiver disponível (depende do envio de mensagens)."
      />
      <CorpoDaLista q={st.lista} oque="os modelos de e-mail">
        <TabelaResponsiva rotulo="Modelos de e-mail" semEnvoltorioDesktop>
          <table>
            <thead>
              <tr>
                <th>Modelo</th>
                <th>Assunto</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {(st.lista.data ?? []).map((m) => (
                <tr key={m.modelo}>
                  <td>
                    <b>{MODELO_EMAIL_NOME[m.modelo]}</b>
                  </td>
                  <td>{m.assunto}</td>
                  <td className="r">
                    {st.can("financeiro.auxiliares.editar") && (
                      <button className="icon-btn" aria-label={`Editar ${MODELO_EMAIL_NOME[m.modelo]}`} onClick={() => st.setEdit(m)}>
                        <PencilSimple className="ic" />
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
        open={!!st.edit}
        wide
        onClose={() => st.setEdit(null)}
        title={st.edit ? `Modelo: ${MODELO_EMAIL_NOME[st.edit.modelo]}` : ""}
        footer={
          <>
            <button className="btn ghost" onClick={() => st.setEdit(null)}>
              Cancelar
            </button>
            <button className="btn primary" onClick={st.executar} disabled={st.ocupado} aria-busy={st.ocupado}>
              Salvar
            </button>
          </>
        }
      >
        {st.edit && (
          <div className="fgrid g2">
            <Field label="Assunto" span={2}>
              <Input value={st.edit.assunto} onChange={(e) => st.setEdit({ ...st.edit!, assunto: e.target.value })} />
            </Field>
            <Field label="Texto" span={2} hint={st.edit.modelo === "pix" ? "Variáveis: [codigo], [cliente], [valor], [vencimento], [empresa], [pix]" : "Variáveis: [codigo], [cliente], [valor], [vencimento], [empresa], [link]"}>
              <textarea rows={9} value={st.edit.corpo} onChange={(e) => st.setEdit({ ...st.edit!, corpo: e.target.value })} style={{ width: "100%", padding: 10, border: "1px solid var(--border-strong)", borderRadius: "var(--radius)", font: "inherit", background: "var(--surface)", color: "var(--text)" }} />
            </Field>
          </div>
        )}
      </Modal>
    </div>
  );
}

// ---------- Configurações ----------
function Configuracoes() {
  const st = useConfigFinAux();
  // UX-26: sem isto o número e o texto das faturas abriam vazios, como se não houvesse configuração.
  const falhou = erroDoDetalhe(st.cfg) ? st.cfg : erroDoDetalhe(st.num) ? st.num : null;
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
        <input value={st.ultimo} onChange={(e) => st.setUltimo(e.target.value)} inputMode="numeric" style={{ width: 110, height: 32, textAlign: "right" }} aria-label="Último número usado" disabled={!st.can("financeiro.auxiliares.editar")} />
        <small className="muted">Próximo · {st.proximo}</small>
      </div>
      <div className="fgrid g2" style={{ marginTop: 12 }}>
        <Field label="Texto padrão das faturas" span={2} hint="Observações impressas nas faturas. Vazio = sem texto padrão">
          <textarea
            rows={4}
            value={st.texto}
            onChange={(e) => {
              st.setAlterado(true);
              st.setTexto(e.target.value);
            }}
            disabled={!st.can("financeiro.auxiliares.editar")}
            style={{ width: "100%", padding: 10, border: "1px solid var(--border-strong)", borderRadius: "var(--radius)", font: "inherit", background: "var(--surface)", color: "var(--text)" }}
          />
        </Field>
      </div>
      {st.erro && <small className="err">{st.erro}</small>}
      {st.can("financeiro.auxiliares.editar") && (
        <div className="savebar">
          <button className="btn primary" onClick={st.salvar} disabled={!st.versao} data-testid="salvar-config-fin">
            Salvar configurações
          </button>
        </div>
      )}
    </div>
  );
}
