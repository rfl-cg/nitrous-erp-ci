// Cadastros do financeiro no celular (CEL-13B, molde `config.webp` + abas WAI-ARIA):
// Contas bancárias, Formas de pagamento, Plano de contas + DRE, Categorias DRE, Situações, Centros de custo,
// Tabelas de rateio, Conciliação bancária, Campos extras, Modelos de e-mail e Configurações.
import type { Schemas } from "@nitrous/api-client";
import { CaretRight, List, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { FUSO_BRASILIA, fmtMesAno } from "../../../lib/datas";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl } from "../../../lib/format";
import { parseNum } from "../../../lib/numeros";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha } from "../../../ui/celular/Folha";
import { BuscaCelular } from "../../../ui/celular/ListaCelular";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, Input, InputInteiro, Select, Spinner, Switch, Tabs } from "../../../ui/ui";
import { CamposExtras } from "../../cadastros/Auxiliares";
import { CentrosCusto } from "../../comum/CentrosCusto";
import { CampoCor, CampoNome, colunaEdicao, GruposBloqueados, SituacoesAuxiliar, type ModuloSituacoes } from "../../situacoes/SituacoesAuxiliar";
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
} from "../auxiliares-regras";
import { BancoApiSecao } from "../BancoApiSecao";
import { BoletoConfigForm } from "../BoletoConfig";
import { n4, OQUE, useFinSituacoes } from "../comum";
import { api } from "../../../lib/session";
import "./fin-extras-celular.css";

export default function AuxiliaresCelular() {
  const nav = useNavigate();
  const [aba, setAba] = useEstadoDaTela<AbaFinAux>("fin-aux:aba", () => (new URLSearchParams(location.search).get("aba") as AbaFinAux) || "contas");
  const [indiceAberto, setIndiceAberto] = useState(false);
  const trocar = (v: AbaFinAux) => {
    if (v === "conciliacao") {
      void nav({ to: "/financeiro/conciliacao" });
      return;
    }
    setAba(v);
  };

  return (
    <div className="finx-cel">
      <Tela
        nome="fin-auxiliares"
        topo={
          <Topo
            titulo="Contas, plano e categorias"
            acoes={[{ rotulo: "Todas as seções", icone: List, abre: "dialog", aoTocar: () => setIndiceAberto(true) }]}
          />
        }
      >
        <div className="finx-aux-abas">
          <Tabs items={ABAS_FIN_AUX} value={aba} onChange={trocar} soFoco={["conciliacao"]} />
        </div>

        {aba === "contas" && <ContasBancariasCel />}
        {aba === "formas" && <FormasCel />}
        {aba === "plano" && <PlanoEDreCel />}
        {aba === "dre" && <CategoriasDREC />}
        {aba === "situacoes" && <SituacoesCel />}
        {aba === "centros" && (
          <div className="finx-aux-bloco">
            <CentrosCusto
              perm="financeiro.auxiliares"
              testidNome="centro-nome"
              cabecalho={
                <header>
                  <h2>Centros de custo</h2>
                  <p>Departamentos ou projetos usados para agrupar receitas e despesas e analisar o resultado de cada área do negócio.</p>
                </header>
              }
            />
          </div>
        )}
        {aba === "rateios" && <RateiosCel />}
        {aba === "extras" && (
          <div className="finx-aux-bloco">
            <CamposExtras
              ENT={{ lancamento: "Lançamentos" }}
              perm="financeiro.auxiliares"
              completo
              texto="Aparecem no cadastro de receitas e despesas, na busca avançada e nos relatórios."
              exemplo="Ex.: Número do contrato, Setor."
            />
          </div>
        )}
        {aba === "emails" && <EmailsCel />}
        {aba === "config" && <ConfiguracoesCel />}
      </Tela>

      <Folha aberta={indiceAberto} titulo="Seções do financeiro" onFechar={() => setIndiceAberto(false)}>
        <ul className="finx-indice">
          {ABAS_FIN_AUX.map((item) => (
            <li key={item.value}>
              <button
                type="button"
                aria-current={aba === item.value ? "true" : undefined}
                onClick={() => {
                  setIndiceAberto(false);
                  trocar(item.value);
                }}
              >
                <span>
                  <strong>{item.label}</strong>
                  <small>{item.resumo}</small>
                </span>
                <CaretRight aria-hidden="true" />
              </button>
            </li>
          ))}
        </ul>
      </Folha>
    </div>
  );
}

function ContasBancariasCel() {
  const st = useContasBancarias(true);
  const d = st.lista.data;
  const semRede = !d && st.lista.isPaused && !st.lista.isError;

  return (
    <div className="finx-cel-form">
      <div className="finx-cel-acoes-linha">
        {st.can("financeiro.auxiliares.criar") && (
          <Button type="button" className="cel-bt primary" onClick={st.abrirNova} data-testid="nova-conta">
            <Plus className="ic" aria-hidden="true" />
            Nova conta bancária
          </Button>
        )}
        {st.can("financeiro.baixar") && (
          <Link to="/financeiro/conciliacao" search={{ importar: "1" } as never} className="btn cel-bt" data-testid="importar-extrato-conta">
            Importar extrato bancário
          </Link>
        )}
      </div>

      {!st.lista.isError && d && (
        <div className="finx-aux-resumo">
          <div className="finx-aux-stat">
            <span>Saldo total ({d.ativas} ativas)</span>
            <b className={parseNum(d.saldo_total) < 0 ? "finx-cel-neg" : ""}>{brl(d.saldo_total)}</b>
          </div>
          <div className="finx-aux-stat">
            <span>Open Finance</span>
            <b>
              {d.integradas} de {d.items.length}
            </b>
          </div>
          <div className="finx-aux-stat">
            <span>Conciliações pendentes</span>
            <b>{d.conciliacoes_pendentes}</b>
          </div>
        </div>
      )}

      {semRede ? (
        <div className="cel-cartao finx-cel-cartao">
          <SemConexao detalhe="Conecte-se à internet para consultar as contas bancárias." />
          <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
            Tentar novamente
          </Button>
        </div>
      ) : (
        <CorpoDaLista q={st.lista} oque="as contas bancárias">
          <div className="cel-cartao">
            {(d?.items ?? []).map((c) => (
              <div className={`finx-aux-item ${!c.ativo ? "inativo" : ""}`} key={c.id} data-testid="linha-conta">
                <div className="finx-aux-item-topo">
                  <div className="finx-aux-item-info">
                    <strong>{c.nome}</strong>
                    <small>{c.banco || "—"} · {INTEGRACAO_CONTA[c.integracao]}</small>
                    <small className="mono">{c.agencia || c.conta ? `Ag. ${c.agencia || "—"} / C/C ${c.conta || "—"}` : "Sem agência/conta"}</small>
                    <small className="mono" data-testid="conta-pix">
                      Pix: {c.pix_chave || c.pix_chave_mascarada || "—"}
                    </small>
                  </div>
                  <div className="finx-aux-item-acoes">
                    {st.can("financeiro.auxiliares.editar") && (
                      <button type="button" className="icon-btn" aria-label={`Editar ${c.nome}`} onClick={() => st.abrirEdicao(c)}>
                        <PencilSimple className="ic" />
                      </button>
                    )}
                    {st.can("financeiro.auxiliares.excluir") && (
                      <button type="button" className="icon-btn rm" aria-label={`Excluir ${c.nome}`} onClick={() => void st.excluir(c)}>
                        <Trash className="ic" />
                      </button>
                    )}
                  </div>
                </div>
                <div className="finx-transf-saldos">
                  <span className="finx-cel-mudo">Saldo</span>
                  <b className={parseNum(c.saldo) < 0 ? "finx-cel-neg" : ""}>{brl(c.saldo)}</b>
                </div>
              </div>
            ))}
          </div>
        </CorpoDaLista>
      )}

      <Folha
        aberta={!!st.edit}
        titulo={st.edit?.id ? "Editar conta bancária" : "Nova conta bancária"}
        onFechar={() => st.setEdit(null)}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={() => st.setEdit(null)}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={st.executar} disabled={st.ocupado} carregando={st.ocupado} aria-busy={st.ocupado} data-testid="salvar-conta">
              {st.edit?.id ? "Atualizar" : "Cadastrar"}
            </Button>
          </div>
        }
      >
        <div className="finx-cel-form">
          <ErroApoio consultas={[[st.lojas, OQUE.lojas]]} />
          {st.edit && (
            <>
              {st.erros._ && <div className="note warn">{st.erros._}</div>}
              <Field label="Nome da conta" req error={st.erros.nome}>
                <Input value={st.edit.nome} onChange={(e) => st.setEdit({ ...st.edit!, nome: e.target.value })} data-testid="conta-nome" />
              </Field>
              <div className="finx-cel-par">
                <Field label="Banco">
                  <Input value={st.edit.banco ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, banco: e.target.value })} />
                </Field>
                <Field label="Modalidade da conta">
                  <Select
                    value={st.edit.modalidade ?? "pj"}
                    onChange={(e) => st.setEdit({ ...st.edit!, modalidade: e.target.value as never })}
                    options={[
                      { value: "pj", label: "Conta empresarial (PJ)" },
                      { value: "pf", label: "Pessoa física (PF)" },
                    ]}
                  />
                </Field>
              </div>
              <div className="finx-cel-par">
                <Field label="Agência">
                  <Input value={st.edit.agencia ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, agencia: e.target.value })} placeholder="0000" />
                </Field>
                <Field label="Conta (com dígito)">
                  <Input value={st.edit.conta ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, conta: e.target.value })} placeholder="0000000-0" />
                </Field>
              </div>
              <div className="finx-cel-par">
                <Field label="Código contábil">
                  <Input value={st.edit.codigo_contabil ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, codigo_contabil: e.target.value })} />
                </Field>
                <Field label="Saldo inicial (R$)" error={st.erros.saldo_inicial}>
                  <Input inputMode="decimal" value={st.edit.saldo_inicial} onChange={(e) => st.setEdit({ ...st.edit!, saldo_inicial: e.target.value })} placeholder="0,00" />
                </Field>
              </div>
              <Field label="Importação do extrato">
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
              <div className="finx-cel-par">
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
              <h3>Regras de conciliação</h3>
              {(
                [
                  ["regra_cpf_cnpj", "Correspondência por CPF/CNPJ", "Mesmo valor e mesmo CPF/CNPJ"],
                  ["regra_exata", "Correspondência exata", "Mesmo valor e mesma data de vencimento"],
                  ["regra_aproximada", "Correspondência aproximada", "Mesmo valor e vencimento com tolerância de ±5 dias"],
                  ["regra_descricao", "Correspondência por descrição", "Mesmo valor e descrição parecida (≥ 80%)"],
                ] as const
              ).map(([k, nome, ajuda]) => (
                <label key={k} className="finx-cel-marca">
                  <input type="checkbox" checked={!!st.edit![k]} onChange={(e) => st.setEdit({ ...st.edit!, [k]: e.target.checked })} />
                  <span>
                    {nome}
                    <small className="finx-cel-mudo" style={{ display: "block" }}>{ajuda}</small>
                  </span>
                </label>
              ))}
              <h3>Lojas onde esta conta fica disponível</h3>
              {(st.lojas.data ?? []).map((l) => (
                <label key={l.id} className="finx-cel-marca">
                  <input
                    type="checkbox"
                    checked={(st.edit!.loja_ids ?? []).includes(l.id)}
                    onChange={(e) =>
                      st.setEdit({
                        ...st.edit!,
                        loja_ids: e.target.checked ? [...(st.edit!.loja_ids ?? []), l.id] : (st.edit!.loja_ids ?? []).filter((x) => x !== l.id),
                      })
                    }
                  />
                  <span>{l.nome}</span>
                </label>
              ))}
              {st.edit.id && (
                <label className="finx-cel-marca">
                  <input type="checkbox" checked={st.edit.ativo ?? true} onChange={(e) => st.setEdit({ ...st.edit!, ativo: e.target.checked })} />
                  <span>Conta ativa</span>
                </label>
              )}
            </>
          )}
        </div>
      </Folha>
      {st.confirmNode}
    </div>
  );
}

function FormasCel() {
  const st = useFormasPagamento(true);
  const semRede = !st.lista.data && st.lista.isPaused && !st.lista.isError;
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
    <div className="finx-cel-form">
      {st.can("financeiro.auxiliares.criar") && (
        <div className="finx-cel-acoes-linha">
          <Button type="button" className="cel-bt primary" onClick={st.abrirNova} data-testid="nova-forma">
            <Plus className="ic" aria-hidden="true" />
            Nova forma de pagamento
          </Button>
        </div>
      )}

      {semRede ? (
        <div className="cel-cartao finx-cel-cartao">
          <SemConexao detalhe="Conecte-se à internet para consultar as formas de pagamento." />
          <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
            Tentar novamente
          </Button>
        </div>
      ) : (
        <CorpoDaLista q={st.lista} oque="as formas de pagamento">
          <div className="cel-cartao">
            {(st.lista.data ?? []).map((f) => {
              const modalidade = MODALIDADES_FORMA.find((m) => m.value === f.tipo)?.label ?? (f.tipo === "vale" ? "Vale-compra" : f.tipo);
              const taxas: string[] = [];
              if (parseNum(f.taxa_operadora) > 0) taxas.push(`operadora ${f.taxa_operadora}%`);
              if (parseNum(f.taxa_banco) > 0) taxas.push(`banco ${brl(f.taxa_banco)}`);
              return (
                <div className={`finx-aux-item ${!f.ativo ? "inativo" : ""}`} key={f.id} data-testid="linha-forma">
                  <div className="finx-aux-item-topo">
                    <div className="finx-aux-item-info">
                      <strong>
                        {f.nome}
                        {f.confirmacao_automatica === "sempre" && <span className="pill-t">Confirmação automática</span>}
                        {!f.ativo && <span className="pill-t">Inativa</span>}
                      </strong>
                      <small>
                        {modalidade}
                        {f.conta_bancaria_nome ? ` · ${f.conta_bancaria_nome}` : ""}
                      </small>
                      <small className="num">
                        até {f.max_parcelas} vezes · {f.intervalo_dias} dias
                        {taxas.length > 0 ? ` · ${taxas.join(" · ")}` : ""}
                      </small>
                    </div>
                    <div className="finx-aux-item-acoes">
                      {st.can("financeiro.auxiliares.editar") && (
                        <button type="button" className="icon-btn" aria-label={`Editar ${f.nome}`} onClick={() => st.abrirEdicao(f)}>
                          <PencilSimple className="ic" />
                        </button>
                      )}
                      {st.can("financeiro.auxiliares.excluir") && (
                        <button type="button" className="icon-btn rm" aria-label={`Excluir ${f.nome}`} onClick={() => void st.excluir(f)}>
                          <Trash className="ic" />
                        </button>
                      )}
                    </div>
                  </div>
                  <div className="finx-cel-acoes-linha">{DISP[f.disponivel_em]}</div>
                </div>
              );
            })}
          </div>
        </CorpoDaLista>
      )}

      <Folha
        aberta={!!st.edit}
        titulo={st.edit?.id ? "Editar forma de pagamento" : "Nova forma de pagamento"}
        onFechar={() => st.setEdit(null)}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={() => st.setEdit(null)}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={st.executar} disabled={st.ocupado} carregando={st.ocupado} aria-busy={st.ocupado} data-testid="salvar-forma">
              {st.edit?.id ? "Atualizar" : "Cadastrar"}
            </Button>
          </div>
        }
      >
        <div className="finx-cel-form">
          <ErroApoio consultas={[[st.contas, OQUE.contas]]} />
          {st.edit && (
            <>
              {st.erros._ && <div className="note warn">{st.erros._}</div>}
              <Field label="Nome" req error={st.erros.nome}>
                <Input value={st.edit.nome} onChange={(e) => st.setEdit({ ...st.edit!, nome: e.target.value })} data-testid="forma-nome" />
              </Field>
              <Field label="Modalidade" req error={st.erros.tipo} hint="Dinheiro, cartão, boleto, Pix…">
                <Select
                  value={st.edit.tipo}
                  onChange={(e) => st.setEdit({ ...st.edit!, tipo: e.target.value as never })}
                  options={st.edit.tipo === "vale" ? [{ value: "vale", label: "Vale-compra" }, ...MODALIDADES_FORMA] : MODALIDADES_FORMA}
                />
              </Field>
              <Field label="Conta bancária" error={st.erros.conta_bancaria_id} hint="Destino do dinheiro (recebimento) ou origem (pagamento)">
                <Select
                  value={st.edit.conta_bancaria_id ?? ""}
                  onChange={(e) => st.setEdit({ ...st.edit!, conta_bancaria_id: e.target.value || undefined })}
                  placeholder="Nenhuma"
                  options={(st.contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
                />
              </Field>
              <Field label="Disponível em">
                <Select
                  value={st.edit.disponivel_em ?? "pagar_receber"}
                  onChange={(e) => st.setEdit({ ...st.edit!, disponivel_em: e.target.value as never })}
                  options={[
                    { value: "pagar_receber", label: "Contas a pagar e receber" },
                    { value: "pagar", label: "Só contas a pagar" },
                    { value: "receber", label: "Só contas a receber" },
                  ]}
                />
              </Field>
              <Field label="Confirmação automática" hint="Sempre = o lançamento é criado já baixado">
                <Select
                  value={st.edit.confirmacao_automatica ?? "nunca"}
                  onChange={(e) => st.setEdit({ ...st.edit!, confirmacao_automatica: e.target.value as never })}
                  options={[
                    { value: "nunca", label: "Nunca confirmar automático" },
                    { value: "sempre", label: "Sempre confirmar automático" },
                  ]}
                />
              </Field>
              <div className="finx-cel-par">
                <Field label="Nº máximo de parcelas" error={st.erros.max_parcelas} hint="0 = 12">
                  <InputInteiro min={0} max={120} vazio={0} value={st.edit.max_parcelas} onChange={(n) => st.setEdit({ ...st.edit!, max_parcelas: n ?? 0 })} data-testid="forma-max-parcelas" />
                </Field>
                <Field label="Intervalo entre parcelas (dias)" error={st.erros.intervalo_dias} hint="0 = 30">
                  <InputInteiro min={0} max={365} vazio={0} value={st.edit.intervalo_dias} onChange={(n) => st.setEdit({ ...st.edit!, intervalo_dias: n ?? 0 })} data-testid="forma-intervalo-dias" />
                </Field>
              </div>
              <Field label="1ª parcela (dias)" error={st.erros.prazo_primeira_dias}>
                <InputInteiro min={0} max={365} vazio={0} value={st.edit.prazo_primeira_dias} onChange={(n) => st.setEdit({ ...st.edit!, prazo_primeira_dias: n ?? 0 })} data-testid="forma-prazo-primeira" />
              </Field>
              <div className="finx-cel-par">
                <Field label="Taxa do banco (R$)" error={st.erros.taxa_banco}>
                  <Input inputMode="decimal" value={st.edit.taxa_banco ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, taxa_banco: e.target.value })} placeholder="0,00" />
                </Field>
                <Field label="Taxa da operadora (%)" error={st.erros.taxa_operadora}>
                  <Input inputMode="decimal" value={st.edit.taxa_operadora ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, taxa_operadora: e.target.value })} placeholder="0,00" />
                </Field>
              </div>
              <div className="finx-cel-par">
                <Field label="Multa por atraso (%)" error={st.erros.juros_multa_pct}>
                  <Input inputMode="decimal" value={st.edit.juros_multa_pct ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, juros_multa_pct: e.target.value })} placeholder="0,00" />
                </Field>
                <Field label="Juros de mora (%)" error={st.erros.juros_mora_pct}>
                  <Input inputMode="decimal" value={st.edit.juros_mora_pct ?? ""} onChange={(e) => st.setEdit({ ...st.edit!, juros_mora_pct: e.target.value })} placeholder="0,00" />
                </Field>
              </div>
              <label className="finx-cel-marca">
                <input type="checkbox" checked={!!st.edit.emite_boleto} onChange={(e) => st.setEdit({ ...st.edit!, emite_boleto: e.target.checked })} disabled={st.edit.tipo !== "boleto"} />
                <span>Emitir boletos (só modalidade Boleto)</span>
              </label>
              <label className="finx-cel-marca">
                <input type="checkbox" checked={st.edit.ativo ?? true} onChange={(e) => st.setEdit({ ...st.edit!, ativo: e.target.checked })} />
                <span>Ativa</span>
              </label>
              {st.erros.emite_boleto && <small className="err">{st.erros.emite_boleto}</small>}
              {st.edit.id && st.edit.emite_boleto && <BoletoConfigForm formaId={st.edit.id} contaPadrao={st.edit.conta_bancaria_id} embutido />}
              {!st.edit.id && st.edit.emite_boleto && <p className="finx-cel-mudo">Salve a forma para configurar o banco, a carteira e o convênio do boleto.</p>}
            </>
          )}
        </div>
      </Folha>
      {st.confirmNode}
    </div>
  );
}

function PlanoEDreCel() {
  const dre = useDreResumoPlano();
  const st = usePlanoContas(true);
  const semRede = !st.lista.data && st.lista.isPaused && !st.lista.isError;

  return (
    <div className="finx-cel-form">
      {st.can("financeiro.auxiliares.criar") && (
        <div className="finx-cel-acoes-linha">
          <Button type="button" className="cel-bt primary" onClick={() => st.setEdit({ mae: st.maes[0]?.id ?? "", nome: "", ativo: true })} data-testid="nova-conta-plano">
            <Plus className="ic" aria-hidden="true" />
            Nova conta do plano
          </Button>
        </div>
      )}

      <BuscaCelular rotulo="Buscar conta do plano" valor={st.q} aoMudar={st.setQ} />

      {semRede ? (
        <div className="cel-cartao finx-cel-cartao">
          <SemConexao detalhe="Conecte-se à internet para consultar o plano de contas." />
          <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
            Tentar novamente
          </Button>
        </div>
      ) : (
        <CorpoDaLista q={st.lista} oque="o plano de contas">
          <div className="cel-cartao">
            {st.visiveis.map((p) => (
              <div
                key={p.id}
                className={`finx-aux-item nivel-${p.nivel} ${p.nome === "Pró-labore" ? "prolabore" : ""} ${!p.ativo ? "inativo" : ""}`}
              >
                <div className="finx-aux-item-topo">
                  <div className="finx-aux-item-info">
                    <strong>
                      <span className="mono">{p.codigo}</span> {p.nome}
                      {!p.ativo && <span className="pill-t">Inativa</span>}
                    </strong>
                    {p.nivel === 3 && (
                      <small>
                        {p.movimentacao === "pagamento" ? "Pagamentos" : "Recebimentos"} · {p.categoria_dre || "Não mostrar no DRE"}
                      </small>
                    )}
                  </div>
                  <div className="finx-aux-item-acoes">
                    {st.can("financeiro.auxiliares.editar") && (
                      <button
                        type="button"
                        className="icon-btn"
                        aria-label={`Editar ${p.nome}`}
                        onClick={() => st.setEdit({ id: p.id, versao: p.atualizado_em, mae: p.parent_id ?? "", nome: p.nome, ativo: p.ativo })}
                      >
                        <PencilSimple className="ic" />
                      </button>
                    )}
                    {st.can("financeiro.auxiliares.excluir") && p.nivel === 3 && !p.sistema && (
                      <button type="button" className="icon-btn rm" aria-label={`Excluir ${p.nome}`} onClick={() => void st.excluir(p)}>
                        <Trash className="ic" />
                      </button>
                    )}
                  </div>
                </div>
              </div>
            ))}
          </div>
        </CorpoDaLista>
      )}

      {dre.podeVerDre && (
        <section className="cel-cartao finx-cel-cartao" aria-label="Resumo da DRE">
          <div className="finx-cartao-cab">
            <h2>DRE · {fmtMesAno(new Date(), FUSO_BRASILIA)}</h2>
            <Link to="/financeiro/dre" className="btn cel-bt">
              Abrir DRE
            </Link>
          </div>
          {dre.dre.isLoading ? (
            <Spinner />
          ) : dre.dre.isError ? (
            <p role="status" className="finx-cel-mudo">
              Não foi possível carregar a DRE do mês.
            </p>
          ) : (
            dre.trecho.length > 0 && (
              <dl className="finx-dre-dl">
                {dre.trecho.map((linha) => (
                  <div key={linha.id ?? linha.nome} className={/^pró-labore/i.test(linha.nome) ? "fin-indicador-prolabore" : linha.tipo === "totalizador" ? "fin-plano-dre-total" : undefined}>
                    <dt>
                      {linha.tipo === "totalizador" ? "= " : linha.tipo === "despesa" ? "− " : ""}
                      {linha.nome}
                    </dt>
                    <dd>{brl(linha.total)}</dd>
                  </div>
                ))}
              </dl>
            )
          )}
        </section>
      )}

      <Folha
        aberta={!!st.edit}
        titulo={st.edit?.id ? "Editar conta" : "Nova conta"}
        onFechar={() => st.setEdit(null)}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={() => st.setEdit(null)}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={st.executar} disabled={st.ocupado} carregando={st.ocupado} aria-busy={st.ocupado} data-testid="salvar-conta-plano">
              {st.edit?.id ? "Atualizar" : "Cadastrar"}
            </Button>
          </div>
        }
      >
        {st.edit && (
          <div className="finx-cel-form">
            {!st.edit.id && (
              <Field label="Conta mãe" req error={st.erros.conta_mae_id} hint="A conta fica abaixo da conta mãe e classifica pagamentos ou recebimentos">
                <Select value={st.edit.mae} onChange={(e) => st.setEdit({ ...st.edit!, mae: e.target.value })} options={st.maes.map((m) => ({ value: m.id, label: `${m.codigo} - ${m.nome}` }))} />
              </Field>
            )}
            <Field label="Nome" req error={st.erros.nome}>
              <Input value={st.edit.nome} onChange={(e) => st.setEdit({ ...st.edit!, nome: e.target.value })} data-testid="conta-plano-nome" />
            </Field>
            <Field label="Ativa">
              <Switch checked={st.edit.ativo} onChange={(v) => st.setEdit({ ...st.edit!, ativo: v })} label="Ativa" />
            </Field>
          </div>
        )}
      </Folha>
      {st.confirmNode}
    </div>
  );
}

function CategoriasDREC() {
  const st = useCategoriasDRE(true);
  const semRede = !st.lista.data && st.lista.isPaused && !st.lista.isError;

  return (
    <div className="finx-cel-form">
      {st.can("financeiro.auxiliares.criar") && (
        <div className="finx-cel-acoes-linha">
          <Button type="button" className="cel-bt primary" onClick={() => st.setEdit({ nome: "", tipo: "despesa", ativo: true, conta_ids: [] })}>
            <Plus className="ic" aria-hidden="true" />
            Nova categoria DRE
          </Button>
        </div>
      )}

      {semRede ? (
        <div className="cel-cartao finx-cel-cartao">
          <SemConexao detalhe="Conecte-se à internet para consultar as categorias da DRE." />
          <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
            Tentar novamente
          </Button>
        </div>
      ) : (
        <CorpoDaLista q={st.lista} oque="as categorias do DRE">
          <div className="cel-cartao">
            {st.itens.map((c) => (
              <div key={c.id} className={`finx-aux-item ${c.parent_id ? "nivel-2" : "nivel-1"} ${!c.ativo ? "inativo" : ""}`}>
                <div className="finx-aux-item-topo">
                  <div className="finx-aux-item-info">
                    <strong>
                      {c.nome}
                      {c.padrao && <span className="pill-t">Padrão</span>}
                      {!c.ativo && <span className="pill-t">Inativa</span>}
                    </strong>
                    <small>{TIPO_DRE_ROTULO[c.tipo]}</small>
                    {c.contas.length > 0 && <small>{c.contas.map((x) => `${x.codigo} ${x.nome}`).join(", ")}</small>}
                  </div>
                  <div className="finx-aux-item-acoes">
                    {st.controles(c.id, c.nome)}
                    {st.can("financeiro.auxiliares.editar") && (
                      <button
                        type="button"
                        className="icon-btn"
                        aria-label={`Editar ${c.nome}`}
                        onClick={() => st.setEdit({ id: c.id, versao: c.atualizado_em, parent_id: c.parent_id ?? undefined, nome: c.nome, tipo: c.tipo, ativo: c.ativo, conta_ids: c.contas.map((x) => x.id) })}
                      >
                        <PencilSimple className="ic" />
                      </button>
                    )}
                    {st.can("financeiro.auxiliares.excluir") && !c.padrao && (
                      <button type="button" className="icon-btn rm" aria-label={`Excluir ${c.nome}`} onClick={() => void st.excluir(c)}>
                        <Trash className="ic" />
                      </button>
                    )}
                  </div>
                </div>
              </div>
            ))}
          </div>
        </CorpoDaLista>
      )}

      <Folha
        aberta={!!st.edit}
        titulo={st.edit?.id ? "Editar categoria DRE" : "Nova categoria DRE"}
        onFechar={() => st.setEdit(null)}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={() => st.setEdit(null)}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={st.executar} disabled={st.ocupado} carregando={st.ocupado} aria-busy={st.ocupado}>
              {st.edit?.id ? "Atualizar" : "Cadastrar"}
            </Button>
          </div>
        }
      >
        <div className="finx-cel-form">
          <ErroApoio consultas={[[st.plano, OQUE.plano]]} />
          {st.edit && (
            <>
              <Field label="Grupo" hint="Sem grupo, a categoria é uma linha principal da DRE" error={st.erros.parent_id}>
                <Select
                  value={st.edit.parent_id ?? ""}
                  onChange={(e) => st.setEdit({ ...st.edit!, parent_id: e.target.value || undefined })}
                  placeholder="Nenhum"
                  options={st.grupos.filter((g) => g.id !== st.edit!.id).map((g) => ({ value: g.id, label: `${TIPO_DRE_ROTULO[g.tipo].slice(0, 3)} ${g.nome}` }))}
                />
              </Field>
              <Field label="Tipo" req hint="Receita soma, despesa subtrai, totalizador acumula" error={st.erros.tipo}>
                <Select
                  value={st.edit.tipo}
                  onChange={(e) => st.setEdit({ ...st.edit!, tipo: e.target.value as never, conta_ids: [] })}
                  options={Object.entries(TIPO_DRE_ROTULO).map(([value, label]) => ({ value, label }))}
                />
              </Field>
              <Field label="Nome" req error={st.erros.nome}>
                <Input value={st.edit.nome} onChange={(e) => st.setEdit({ ...st.edit!, nome: e.target.value })} />
              </Field>
              <Field label="Ativa" hint="Inativa é ocultada do relatório, mantendo as contas">
                <Switch checked={st.edit.ativo ?? true} onChange={(v) => st.setEdit({ ...st.edit!, ativo: v })} label="Ativa" />
              </Field>
              {st.edit.tipo !== "totalizador" && (
                <>
                  <h3>Vincule as contas do plano de contas</h3>
                  <p className="finx-cel-mudo">Os lançamentos dessas contas são somados nesta linha da DRE. {st.erros.conta_ids}</p>
                  <div className="finx-lista-toggles">
                    {st.contasPossiveis.map((p) => (
                      <label key={p.id} className="finx-cel-marca">
                        <input
                          type="checkbox"
                          checked={st.edit!.conta_ids.includes(p.id)}
                          onChange={(e) =>
                            st.setEdit({
                              ...st.edit!,
                              conta_ids: e.target.checked ? [...st.edit!.conta_ids, p.id] : st.edit!.conta_ids.filter((x) => x !== p.id),
                            })
                          }
                        />
                        <span>
                          {p.codigo} {p.nome}
                          {p.categoria_dre && p.categoria_dre_id !== st.edit!.id && <small className="finx-cel-mudo"> (hoje em {p.categoria_dre})</small>}
                        </span>
                      </label>
                    ))}
                  </div>
                </>
              )}
            </>
          )}
        </div>
      </Folha>
      {st.confirmNode}
    </div>
  );
}

type SitEdit = Schemas["FinSituacaoInput"] & { id?: string };

function SituacoesCel() {
  // erro-silencioso: tratado em SituacoesAuxiliar
  const lista = useFinSituacoes();
  const modulo: ModuloSituacoes<Schemas["FinSituacao"], SitEdit> = {
    permissao: "financeiro.auxiliares",
    lista,
    chaveConsulta: ["fin-situacoes"],
    paraEditor: (s) => ({ versao: s.atualizado_em, id: s.id, nome: s.nome, cor: s.cor, quitado: s.quitado, padrao: s.padrao, permite_edicao: s.permite_edicao, exibir_listagem: s.exibir_listagem, grupos_bloqueados: s.grupos_bloqueados }),
    nova: () => ({ nome: "", cor: "cinza", quitado: false, padrao: false, permite_edicao: true, exibir_listagem: true, grupos_bloqueados: [] }),
    ordenar: (corpo) => api.call(api.client.PUT("/financeiro/situacoes/ordem", { body: corpo })),
    criar: (body) => api.call(api.client.POST("/financeiro/situacoes", { body })),
    atualizar: (id, body) => api.call(api.client.PUT("/financeiro/situacoes/{id}", { params: { path: { id } }, body })),
    excluir: (s) => api.call(api.client.DELETE("/financeiro/situacoes/{id}", { params: { path: { id: s.id } } })),
    cabecalho: { titulo: "Situações do lançamento", texto: "Cada receita ou despesa recebe uma situação, que define se ela está quitada ou pendente.", testidNova: "nova-situacao-fin" },
    colunas: [{ cab: "Lançamento", cel: (s) => (s.quitado ? "Quitado" : "Pendente") }, colunaEdicao("Bloqueia")],
    etiquetaPadrao: (s) => s.sistema,
    podeExcluir: (s) => !s.sistema,
    confirmarExclusao: (s) => ({ titulo: `Excluir ${s.nome}?`, texto: "Situações de fábrica, a padrão e as que têm lançamentos não podem ser excluídas." }),
    modal: { titulo: (e) => (e.id ? "Editar situação" : "Nova situação"), salvar: (e) => (e.id ? "Atualizar" : "Cadastrar") },
    corpo: ({ edit, alterar, erros, grupos, podeGrupos }) => (
      <div className="finx-cel-form">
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
          <div className="f">
            <span>Bloqueie grupos de usuários nesta situação</span>
            <GruposBloqueados edit={edit} alterar={alterar} grupos={grupos} comMoldura />
          </div>
        )}
      </div>
    ),
  };
  return (
    <div className="finx-aux-bloco">
      <SituacoesAuxiliar m={modulo} />
    </div>
  );
}

function RateiosCel() {
  const st = useRateiosAux(true);
  const semRede = !st.lista.data && st.lista.isPaused && !st.lista.isError;

  return (
    <div className="finx-cel-form">
      {st.can("financeiro.auxiliares.criar") && (
        <div className="finx-cel-acoes-linha">
          <Button type="button" className="cel-bt primary" onClick={st.abrirNova} data-testid="nova-tabela-rateio">
            <Plus className="ic" aria-hidden="true" />
            Nova tabela de rateio
          </Button>
        </div>
      )}

      {semRede ? (
        <div className="cel-cartao finx-cel-cartao">
          <SemConexao detalhe="Conecte-se à internet para consultar as tabelas de rateio." />
          <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
            Tentar novamente
          </Button>
        </div>
      ) : (
        <CorpoDaLista
          q={st.lista}
          oque="as tabelas de rateio"
          vazio={(st.lista.data ?? []).length === 0 ? <Empty title="Nenhuma tabela de rateio cadastrada" text="Armazene uma divisão pronta de receitas e despesas entre planos de contas e centros de custo." /> : null}
        >
          <div className="cel-cartao">
            {(st.lista.data ?? []).map((t) => (
              <div className={`finx-aux-item ${!t.ativo ? "inativo" : ""}`} key={t.id}>
                <div className="finx-aux-item-topo">
                  <div className="finx-aux-item-info">
                    <strong>{t.nome}</strong>
                    <small>{DISP_ROTULO[t.disponivel_em]}</small>
                    <small>{t.itens.map((i) => `${i.plano_conta_nome} ${n4(parseNum(i.percentual))}%`).join(" · ")}</small>
                  </div>
                  <div className="finx-aux-item-acoes">
                    {st.can("financeiro.auxiliares.editar") && (
                      <button type="button" className="icon-btn" aria-label={`Editar ${t.nome}`} onClick={() => st.abrirEdicao(t)}>
                        <PencilSimple className="ic" />
                      </button>
                    )}
                    {st.can("financeiro.auxiliares.excluir") && (
                      <button type="button" className="icon-btn rm" aria-label={`Excluir ${t.nome}`} onClick={() => void st.excluir(t)}>
                        <Trash className="ic" />
                      </button>
                    )}
                  </div>
                </div>
              </div>
            ))}
          </div>
        </CorpoDaLista>
      )}

      <Folha
        aberta={!!st.edit}
        titulo={st.edit?.id ? "Editar tabela de rateio" : "Nova tabela de rateio"}
        onFechar={() => st.setEdit(null)}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={() => st.setEdit(null)}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={st.executar} disabled={st.ocupado} carregando={st.ocupado} aria-busy={st.ocupado} data-testid="salvar-tabela-rateio">
              {st.edit?.id ? "Atualizar" : "Cadastrar"}
            </Button>
          </div>
        }
      >
        <div className="finx-cel-form">
          <ErroApoio
            consultas={[
              [st.plano, OQUE.plano],
              [st.centros, OQUE.centros],
            ]}
          />
          {st.edit && (
            <>
              <Field label="Nome" req error={st.erros.nome}>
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
              {st.edit.itens.map((it, i) => (
                <div className="finx-rateio-linha" key={i}>
                  <div className="finx-rateio-cab">
                    <strong>Linha {i + 1}</strong>
                    <button
                      type="button"
                      className="icon-btn"
                      onClick={() => st.setEdit({ ...st.edit!, itens: st.edit!.itens.filter((_, j) => j !== i) })}
                      aria-label={`Remover linha ${i + 1}`}
                    >
                      <Trash className="ic" />
                    </button>
                  </div>
                  <Field label={`Plano de contas da linha ${i + 1}`}>
                    <SelectBusca
                      value={it.plano_conta_id}
                      onChange={(e) => st.setEdit({ ...st.edit!, itens: st.edit!.itens.map((x, j) => (j === i ? { ...x, plano_conta_id: e.target.value } : x)) })}
                      aria-label={`Plano de contas da linha ${i + 1}`}
                      placeholder="Selecione"
                      options={st.planos.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))}
                    />
                  </Field>
                  <div className="finx-cel-par">
                    <Field label={`Centro de custo da linha ${i + 1}`}>
                      <Select
                        value={it.centro_custo_id}
                        onChange={(e) => st.setEdit({ ...st.edit!, itens: st.edit!.itens.map((x, j) => (j === i ? { ...x, centro_custo_id: e.target.value } : x)) })}
                        placeholder="Nenhum"
                        options={(st.centros.data ?? []).map((c) => ({ value: c.id, label: c.nome }))}
                      />
                    </Field>
                    <Field label={`Porcentagem da linha ${i + 1}`}>
                      <Input
                        inputMode="decimal"
                        value={it.percentual}
                        onChange={(e) => st.setEdit({ ...st.edit!, itens: st.edit!.itens.map((x, j) => (j === i ? { ...x, percentual: e.target.value } : x)) })}
                      />
                    </Field>
                  </div>
                </div>
              ))}
              {st.erros.itens && <small className="err">{st.erros.itens}</small>}
              <Button
                type="button"
                className="cel-bt"
                onClick={() => st.setEdit({ ...st.edit!, itens: [...st.edit!.itens, { plano_conta_id: "", centro_custo_id: "", percentual: st.soma < 100 ? n4(100 - st.soma) : "" }] })}
              >
                <Plus className="ic" aria-hidden="true" />
                Adicionar plano de contas
              </Button>
              <p className="finx-cel-mudo num">
                Total rateado <b>{n4(st.soma)}%</b> · Restante <b className={Math.abs(100 - st.soma) > 0.0001 ? "finx-cel-neg" : ""}>{n4(100 - st.soma)}%</b>
              </p>
            </>
          )}
        </div>
      </Folha>
      {st.confirmNode}
    </div>
  );
}

function EmailsCel() {
  const st = useEmailsAux();
  const semRede = !st.lista.data && st.lista.isPaused && !st.lista.isError;

  return (
    <div className="finx-cel-form">
      {semRede ? (
        <div className="cel-cartao finx-cel-cartao">
          <SemConexao detalhe="Conecte-se à internet para consultar os modelos de e-mail." />
          <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
            Tentar novamente
          </Button>
        </div>
      ) : (
        <CorpoDaLista q={st.lista} oque="os modelos de e-mail">
          <div className="cel-cartao">
            {(st.lista.data ?? []).map((m) => (
              <div className="finx-aux-item" key={m.modelo}>
                <div className="finx-aux-item-topo">
                  <div className="finx-aux-item-info">
                    <strong>{MODELO_EMAIL_NOME[m.modelo]}</strong>
                    <small>{m.assunto}</small>
                  </div>
                  {st.can("financeiro.auxiliares.editar") && (
                    <div className="finx-aux-item-acoes">
                      <button type="button" className="icon-btn" aria-label={`Editar ${MODELO_EMAIL_NOME[m.modelo]}`} onClick={() => st.setEdit(m)}>
                        <PencilSimple className="ic" />
                      </button>
                    </div>
                  )}
                </div>
              </div>
            ))}
          </div>
        </CorpoDaLista>
      )}

      <Folha
        aberta={!!st.edit}
        titulo={st.edit ? `Modelo: ${MODELO_EMAIL_NOME[st.edit.modelo]}` : ""}
        onFechar={() => st.setEdit(null)}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={() => st.setEdit(null)}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={st.executar} disabled={st.ocupado} carregando={st.ocupado} aria-busy={st.ocupado}>
              Salvar
            </Button>
          </div>
        }
      >
        {st.edit && (
          <div className="finx-cel-form">
            <Field label="Assunto">
              <Input value={st.edit.assunto} onChange={(e) => st.setEdit({ ...st.edit!, assunto: e.target.value })} />
            </Field>
            <Field
              label="Texto"
              hint={st.edit.modelo === "pix" ? "Variáveis: [codigo], [cliente], [valor], [vencimento], [empresa], [pix]" : "Variáveis: [codigo], [cliente], [valor], [vencimento], [empresa], [link]"}
            >
              <textarea rows={9} className="finx-cel-textarea" value={st.edit.corpo} onChange={(e) => st.setEdit({ ...st.edit!, corpo: e.target.value })} />
            </Field>
          </div>
        )}
      </Folha>
    </div>
  );
}

function ConfiguracoesCel() {
  const st = useConfigFinAux();
  const falhou = erroDoDetalhe(st.cfg) ? st.cfg : erroDoDetalhe(st.num) ? st.num : null;
  if (falhou) {
    return (
      <div className="cel-cartao finx-cel-cartao">
        <h2>Configurações financeiras</h2>
        <ErroCarregar q={falhou} oque="as configurações financeiras" />
      </div>
    );
  }
  return (
    <section className="cel-cartao finx-cel-cartao">
      <h2>Configurações financeiras</h2>
      <p className="finx-cel-mudo">O último número de cada registro vale só para a loja atual.</p>
      <div className="finx-cel-form">
        <Field label="Último número usado" hint={`Lançamentos financeiros (pagar e receber). Próximo · ${st.proximo}`}>
          <Input
            value={st.ultimo}
            onChange={(e) => st.setUltimo(e.target.value)}
            inputMode="numeric"
            aria-label="Último número usado"
            disabled={!st.can("financeiro.auxiliares.editar")}
          />
        </Field>
        <Field label="Texto padrão das faturas" hint="Observações impressas nas faturas. Vazio = sem texto padrão">
          <textarea
            rows={4}
            className="finx-cel-textarea"
            value={st.texto}
            onChange={(e) => {
              st.setAlterado(true);
              st.setTexto(e.target.value);
            }}
            disabled={!st.can("financeiro.auxiliares.editar")}
          />
        </Field>
        {st.erro && <small className="err">{st.erro}</small>}
        {st.can("financeiro.auxiliares.editar") && (
          <Button
            type="button"
            className="cel-bt primary alto finx-cel-rodape-cheio"
            onClick={st.salvar}
            disabled={!st.versao || st.salvando}
            carregando={st.salvando}
            title={!st.versao ? "Aguarde o carregamento das configurações atuais" : undefined}
            data-testid="salvar-config-fin"
          >
            {!st.versao ? "Carregando configurações…" : "Salvar configurações"}
          </Button>
        )}
      </div>
    </section>
  );
}
