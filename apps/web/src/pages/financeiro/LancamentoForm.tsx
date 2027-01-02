import { ArrowLeft } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl } from "../../lib/format";
import { parseNum } from "../../lib/numeros";
import { useSaidaSegura } from "../../lib/saida-segura";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../ui/ErroCarregar";
import { SelectBusca } from "../../ui/SelectBusca";
import { Field, Input, Modal, Select, Spinner } from "../../ui/ui";
import { CamposExtrasInputs } from "../estoque/comum";
import { ClassificacaoLinhas } from "./BaixaClassificacao";
import { CodigoBarrasCampo } from "./CodigoBarrasCampo";
import { dataBRd, EntidadeEscolhida, ENTIDADES, FinTabs, OQUE, RECEBIDO, ROTA, StatusSelo, TITULO, type EntidadeTipo, type Tipo } from "./comum";
import { useLancamentoForm } from "./lancamento-form-regras";
import { RateioModal, ResumoRateio } from "./Rateio";

const LancamentoFormCelular = lazy(() => import("./celular/LancamentoFormCelular"));

export function LancamentoForm({ tipo, id }: { tipo: Tipo; id?: string }) {
  return <VistaPorModo celular={<LancamentoFormCelular tipo={tipo} id={id} />} mesa={<LancamentoFormMesa tipo={tipo} id={id} />} />;
}

function LancamentoFormMesa({ tipo, id }: { tipo: Tipo; id?: string }) {
  const vm = useLancamentoForm(tipo, id);
  const saida = useSaidaSegura(vm.tocou);
  vm.registrarLiberarSaida(saida.liberar);
  const salvar = (motivoExcecao?: string) => vm.salvar(motivoExcecao, saida.liberar);

  if (id && (vm.atual.isLoading || (vm.l && !vm.versao))) return <Spinner />;
  // sem isto a falha abria o formulário vazio, como se fosse um lançamento novo (TD-ERRO-LISTAS-d)
  if (id && erroDoDetalhe(vm.atual)) return <ErroCarregar q={vm.atual} oque="o lançamento" />;
  const entLabel = ENTIDADES.find((x) => x.value === vm.f.entidadeTipo)?.label ?? "Pessoa";

  return (
    <>
      {saida.node}
      {vm.gerenteNode}
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">
            <Link to={ROTA[tipo]} className="back">
              <ArrowLeft className="ic" /> {TITULO[tipo]}
            </Link>{" "}
            › {id ? "Editar" : "Novo"}
          </div>
          <h1>{id ? `Editar ${vm.rotulo}` : `Novo ${vm.rotulo}`}</h1>
        </div>
      </div>
      <FinTabs />
      <div className="fin-form">
        <div>
          <section className="fsec reveal">
            <header>
              <h2>Informe os dados do {vm.rotulo}</h2>
              <p>Descrição, data de competência e valor</p>
            </header>
            <div className="fgrid g4">
              <Field label={`Descrição do ${vm.rotulo}`} req span={2} error={vm.erros.descricao}>
                <Input value={vm.f.descricao} onChange={(e) => vm.set("descricao", e.target.value)} data-testid="lanc-descricao" />
              </Field>
              <Field label="Data de competência" req error={vm.erros.competencia}>
                <Input type="date" value={vm.f.competencia} onChange={(e) => vm.set("competencia", e.target.value)} />
              </Field>
              <Field label="Valor (R$)" req error={vm.erros.valor}>
                <Input inputMode="decimal" value={vm.f.valor} onChange={(e) => vm.set("valor", e.target.value)} placeholder="0,00" data-testid="lanc-valor" />
              </Field>
              {tipo === "pagar" && <CodigoBarrasCampo valor={vm.f.codigoBarras} onChange={(v) => vm.set("codigoBarras", v)} onLido={vm.preencherDoCodigo} erro={vm.erros.codigo_barras} lancamentoId={id} />}
            </div>
          </section>

          <section className="fsec reveal">
            <header>
              <h2>
                Selecione {tipo === "pagar" ? "o fornecedor" : "o cliente"} deste {vm.rotulo}
              </h2>
              <p>Busque por nome, CPF ou CNPJ. Para outro tipo de cadastro, use o link ao lado.</p>
            </header>
            <div className="fgrid g4">
              <Field como="grupo" label={`Selecione ${vm.f.entidadeTipo === "funcionario" ? "um funcionário" : `um ${entLabel.toLowerCase()}`}`} span={2} error={vm.erros.pessoa_id ?? vm.erros.funcionario_id}>
                <EntidadeEscolhida
                  tipo={vm.f.entidadeTipo}
                  escolhida={vm.f.entidade}
                  onPick={(p) => vm.set("entidade", p)}
                  onLimpar={() => vm.set("entidade", null)}
                  rotulo="Alterar"
                  espalhado
                />
              </Field>
              <div className="f">
                <span>Outro tipo de cadastro</span>
                <Select
                  value={vm.f.entidadeTipo}
                  onChange={(e) => {
                    vm.set("entidadeTipo", e.target.value as EntidadeTipo);
                    vm.set("entidade", null);
                  }}
                  options={ENTIDADES}
                  aria-label={tipo === "pagar" ? "Não é um fornecedor?" : "Não é um cliente?"}
                />
              </div>
            </div>
          </section>

          <section className="fsec reveal">
            <header>
              <h2>Classifique o lançamento</h2>
              <p>Plano de contas em que o valor entra e centro de custo a que pertence</p>
              <button className="btn hbtn" onClick={() => vm.setRateioAberto(true)} data-testid="ratear">
                Ratear{vm.f.rateio.length > 0 ? ` (${vm.f.rateio.length})` : ""}
              </button>
            </header>
            {vm.f.rateio.length === 0 ? (
              <div className="fgrid g4">
                <Field label="Plano de contas" req span={2} error={vm.erros.plano_conta_id}>
                  <SelectBusca value={vm.f.plano} onChange={(e) => vm.set("plano", e.target.value)} placeholder="Selecione" options={vm.planosDoTipo.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="lanc-plano" />
                </Field>
                <Field label="Centro de custo" span={2} error={vm.erros.centro_custo_id}>
                  <Select value={vm.f.centro} onChange={(e) => vm.set("centro", e.target.value)} placeholder="Nenhum" options={(vm.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
                </Field>
              </div>
            ) : (
              <ResumoRateio linhas={vm.f.rateio} valor={vm.valor} erro={vm.erros.rateio} rotulo="Rateio do lançamento" />
            )}
            {vm.avisosOrc.map((a) => (
              <div key={`${a.orcamento_id}-${a.mes}`} className={`orc-faixa${a.acao === "parar" ? " para" : ""}`} role="status" data-testid="orc-faixa">
                <p>
                  {a.mensagem}
                  {a.acao === "parar"
                    ? vm.can("financeiro.orcamento.excecao")
                      ? " Para salvar, informe o motivo da exceção."
                      : " O orçamento está em «parar»: apenas quem tem a permissão de exceção pode salvar."
                    : ""}
                </p>
              </div>
            ))}
          </section>

          <section className="fsec reveal">
            <header>
              <h2>Defina a forma de pagamento</h2>
              <p>Vencimento, forma de pagamento, conta bancária e parcelamento</p>
              {!id && (
                <div className="fin-seg hbtn" role="group" aria-label="Parcelamento">
                  <button aria-pressed={!vm.f.parcelado} onClick={() => vm.set("parcelado", false)}>
                    Único
                  </button>
                  <button aria-pressed={vm.f.parcelado} onClick={() => vm.set("parcelado", true)} data-testid="parcelado">
                    Parcelado
                  </button>
                </div>
              )}
            </header>
            <div className="fgrid g4">
              <Field label={vm.f.parcelado ? "Vencimento da 1ª parcela" : "Vencimento"} req error={vm.erros.vencimento}>
                <Input type="date" value={vm.f.vencimento} onChange={(e) => vm.set("vencimento", e.target.value)} data-testid="lanc-vencimento" />
              </Field>
              <Field label={tipo === "pagar" ? "Forma de pagamento" : "Forma de recebimento"} req error={vm.erros.forma_pagamento_id}>
                <Select value={vm.f.forma} onChange={(e) => vm.escolherForma(e.target.value)} placeholder="Selecione" options={vm.formasTipo.map((x) => ({ value: x.id, label: x.nome }))} data-testid="lanc-forma" />
              </Field>
              <Field label="Conta bancária" req error={vm.erros.conta_bancaria_id}>
                <Select value={vm.f.conta} onChange={(e) => vm.set("conta", e.target.value)} placeholder="Selecione" options={vm.contasLoja.map((c) => ({ value: c.id, label: c.nome }))} data-testid="lanc-conta" />
              </Field>
              {!id && !vm.f.parcelado ? (
                <Field label={`${RECEBIDO[tipo]}?`} hint={vm.forma?.confirmacao_automatica === "sempre" ? "Esta forma confirma automaticamente" : undefined} error={vm.erros.pago}>
                  <Select value={vm.f.pago} onChange={(e) => vm.set("pago", e.target.value as typeof vm.f.pago)} options={[{ value: "nao", label: "Não" }, { value: "sim", label: "Sim" }]} placeholder={vm.forma?.confirmacao_automatica === "sempre" ? "Sim (automático)" : "Não"} data-testid="lanc-pago" />
                </Field>
              ) : (
                <div />
              )}
              {!id && !vm.f.parcelado && vm.f.pago === "sim" && (
                <Field label={`Data do ${RECEBIDO[tipo].toLowerCase()}`} req error={vm.erros.data_pagamento}>
                  <Input type="date" value={vm.f.dataPagamento} onChange={(e) => vm.set("dataPagamento", e.target.value)} />
                </Field>
              )}
              <Field label="Desconto (R$)" error={vm.erros.desconto}>
                <Input inputMode="decimal" value={vm.f.desconto} onChange={(e) => vm.set("desconto", e.target.value)} placeholder="0,00" />
              </Field>
              <Field label="Juros (R$)" error={vm.erros.juros}>
                <Input inputMode="decimal" value={vm.f.juros} onChange={(e) => vm.set("juros", e.target.value)} placeholder="0,00" />
              </Field>
              {vm.vaiPagar && (
                <Field label="Tarifa bancária (R$)" hint="Debitada da conta além do valor; lançada na DRE como tarifa" error={vm.erros.baixa || vm.erros.tarifa}>
                  <Input inputMode="decimal" value={vm.f.tarifa} onChange={(e) => vm.set("tarifa", e.target.value)} placeholder="0,00" data-testid="lanc-tarifa" />
                </Field>
              )}
            </div>
            {vm.vaiPagar && <ClassificacaoLinhas tipo={tipo} valores={{ juros: 0, desconto: 0, tarifa: parseNum(vm.f.tarifa) }} valor={vm.classif} onChange={vm.setClassif} erros={vm.erros} mostrar={["tarifa"]} />}
            {vm.f.parcelado && (
              <div style={{ marginTop: 14 }}>
                <div className="fgrid g4">
                  <Field label="Número de parcelas" error={vm.erros.parcelamento}>
                    <Input inputMode="numeric" value={vm.f.qtd} onChange={(e) => vm.set("qtd", e.target.value)} data-testid="parcelas-qtd" />
                  </Field>
                  <Field label="Intervalo (dias)">
                    <Input inputMode="numeric" value={vm.f.intervalo} onChange={(e) => vm.set("intervalo", e.target.value)} />
                  </Field>
                </div>
                {vm.parcelas.length > 0 && (
                  <div className="table-wrap fin-parcelas" style={{ marginTop: 10 }}>
                    <table aria-label="Parcelas do lançamento" className="linhas-cartoes">
                      <thead>
                        <tr>
                          <th style={{ width: 70 }}>Parcela</th>
                          <th>Vencimento</th>
                          <th className="r">Valor</th>
                        </tr>
                      </thead>
                      <tbody>
                        {vm.parcelas.map((p, i) => (
                          <tr key={i}>
                            <td className="mono nome" data-label="Parcela">
                              {i + 1}/{vm.parcelas.length}
                            </td>
                            <td data-label="Vencimento">
                              <input type="date" value={p.vencimento} onChange={(e) => vm.set("itens", vm.parcelas.map((x, j) => (j === i ? { ...x, vencimento: e.target.value } : x)))} aria-label={`Vencimento da parcela ${i + 1}`} />
                            </td>
                            <td className="r" data-label="Valor">
                              <input inputMode="decimal" className="num" value={p.valor} onChange={(e) => vm.set("itens", vm.parcelas.map((x, j) => (j === i ? { ...x, valor: e.target.value } : x)))} aria-label={`Valor da parcela ${i + 1}`} style={{ textAlign: "right" }} />
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                    {Math.abs(vm.somaParcelas - vm.valor) > 0.004 && (
                      <small className="err">
                        As parcelas somam {brl(vm.somaParcelas)}, mas o valor é {brl(vm.valor)}.
                      </small>
                    )}
                  </div>
                )}
              </div>
            )}
          </section>

          <section className="fsec reveal">
            <header>
              <h2>Complementos</h2>
              <p>Nota fiscal, observação e campos extras</p>
            </header>
            <div className="fgrid g4">
              <Field label="NF-e">
                <Input value={vm.f.nfe} onChange={(e) => vm.set("nfe", e.target.value)} />
              </Field>
              {tipo === "receber" && (
                <Field label="NFS-e">
                  <Input value={vm.f.nfse} onChange={(e) => vm.set("nfse", e.target.value)} />
                </Field>
              )}
              <Field label={`Observação sobre este ${vm.rotulo}`} span={4}>
                <Input value={vm.f.obs} onChange={(e) => vm.set("obs", e.target.value)} />
              </Field>
            </div>
            <CamposExtrasInputs entidade="lancamento" valores={vm.f.extras} onChange={(v) => vm.set("extras", v)} erros={vm.erros} />
          </section>

          {/* UX-46: o plano de contas, o centro de custo, a forma e a conta que não carregaram, num aviso só antes de «Cadastrar»; o botão
              segue habilitado (hoje já grava sem eles, só o aviso é novo) */}
          <ErroApoio consultas={[[vm.plano, OQUE.plano], [vm.centros, OQUE.centros], [vm.formas, OQUE.formas], [vm.contas, OQUE.contas]]} />
          <div className="savebar">
            <Link to={ROTA[tipo]} className="btn ghost">
              Cancelar
            </Link>
            <button className="btn primary" onClick={() => void salvar()} disabled={vm.salvando} data-testid="salvar-lancamento">
              {id ? "Atualizar" : "Cadastrar"}
            </button>
          </div>
        </div>

        <aside className="fin-resumo reveal" aria-label="Confira o resumo">
          <h3>Confira o resumo</h3>
          <div className="total num">
            {brl(vm.total)}
            {vm.l ? <StatusSelo status={vm.l.status} /> : <span className="status sit-laranja">Em aberto</span>}
          </div>
          <small className="muted">{tipo === "pagar" ? "Total a pagar" : "Total a receber"}</small>
          <dl>
            <dt>Valor</dt>
            <dd>{brl(vm.valor)}</dd>
            {vm.juros > 0 && (
              <>
                <dt>Juros</dt>
                <dd>+ {brl(vm.juros)}</dd>
              </>
            )}
            {vm.desconto > 0 && (
              <>
                <dt>Desconto</dt>
                <dd>− {brl(vm.desconto)}</dd>
              </>
            )}
          </dl>
          <div className="sep" />
          <dl>
            <dt>Competência</dt>
            <dd>{dataBRd(vm.f.competencia)}</dd>
            <dt>Vencimento</dt>
            <dd>{vm.f.vencimento ? dataBRd(vm.f.vencimento) : "a definir"}</dd>
            <dt>{vm.quitado ? "Baixado até" : `${RECEBIDO[tipo]} em`}</dt>
            <dd>{vm.l?.data_baixa ? dataBRd(vm.l.data_baixa) : vm.f.pago === "sim" ? dataBRd(vm.f.dataPagamento) : `Não ${RECEBIDO[tipo].toLowerCase()}`}</dd>
          </dl>
          {vm.f.parcelado && vm.parcelas.length > 0 && (
            <>
              <div className="sep" />
              <small className="muted">
                {vm.parcelas.length} parcelas · de {brl(Math.min(...vm.parcelas.map((p) => parseNum(p.valor))))} a {brl(Math.max(...vm.parcelas.map((p) => parseNum(p.valor))))}
              </small>
            </>
          )}
          {vm.forma && (
            <>
              <div className="sep" />
              <dl>
                <dt>Forma</dt>
                <dd>{vm.forma.nome}</dd>
                <dt>Conta</dt>
                <dd>{vm.contasLoja.find((c) => c.id === vm.f.conta)?.nome ?? "—"}</dd>
              </dl>
            </>
          )}
        </aside>
      </div>

      <Modal
        open={vm.motivo !== null}
        onClose={() => vm.setMotivo(null)}
        title="Orçamento estourado"
        footer={
          <>
            <button className="btn ghost" onClick={() => vm.setMotivo(null)}>
              Cancelar
            </button>
            <button
              className="btn primary"
              disabled={vm.salvando || !(vm.motivo ?? "").trim()}
              onClick={async () => {
                const m = (vm.motivo ?? "").trim();
                vm.setMotivo(null);
                await salvar(m);
              }}
              data-testid="orc-excecao-salvar"
            >
              Salvar com exceção
            </button>
          </>
        }
      >
        <p>{vm.avisosOrc.find((a) => a.acao === "parar")?.mensagem ?? "Este lançamento excede o orçamento da categoria, que está em «parar»."}</p>
        <Field label="Motivo da exceção" req hint="É registrado na auditoria do lançamento.">
          <Input value={vm.motivo ?? ""} maxLength={300} onChange={(e) => vm.setMotivo(e.target.value)} data-testid="orc-excecao-motivo" />
        </Field>
      </Modal>

      {vm.rateioAberto && (
        <RateioModal
          tipo={tipo}
          valor={vm.valor}
          inicial={vm.f.rateio.length ? vm.f.rateio : [{ plano: vm.f.plano, centro: vm.f.centro, percentual: "100,00" }]}
          consulta={vm.tabelas}
          onClose={() => vm.setRateioAberto(false)}
          onSave={(r) => (vm.set("rateio", r), vm.setRateioAberto(false))}
        />
      )}
    </>
  );
}
