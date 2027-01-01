// Cheques recebidos no celular (CEL-13B): lista com busca, pílulas de situação, filtros de «bom para» em folha,
// visão «Em carteira por data», detalhe do cheque em folha (molde `conta`) e folhas de registro, depósito, devolução e repasse.
import { ArrowUUpLeft, Bank, Checks, Handshake, MagnifyingGlass, Plus, Trash } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl, plural } from "../../../lib/format";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha, FolhaDeFiltros } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { BuscaCelular, ListaCelular, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { RodapePaginacao } from "../../../ui/Paginacao";
import { Button, Empty, Field, Input, Select } from "../../../ui/ui";
import { dataBRd, EntidadeEscolhida, OQUE } from "../comum";
import {
  SITUACAO_CHEQUE,
  useCheques,
  useDepositarCheque,
  useDevolverCheque,
  useNovoCheque,
  useRepassarCheque,
  type Cheque,
} from "../cheques-regras";
import "./fin-extras-celular.css";

export default function ChequesCelular() {
  const st = useCheques(true);
  const [detalhe, setDetalhe] = useEstadoDaTela<Cheque | null>("fin-cheques:detalhe", null);
  const [filtrosAberto, setFiltrosAberto] = useEstadoDaTela("fin-cheques:filtros", false);
  const [rascunhoDe, setRascunhoDe] = useEstadoDaTela("fin-cheques:rascunho-de", st.de);
  const [rascunhoAte, setRascunhoAte] = useEstadoDaTela("fin-cheques:rascunho-ate", st.ate);

  const podeCriar = st.can("financeiro.cheques.criar");
  const podeAgir = st.can("financeiro.cheques.editar") && st.can("financeiro.baixar");
  const podeExcluir = st.can("financeiro.cheques.excluir");
  const filtrosAtivos = (st.de ? 1 : 0) + (st.ate ? 1 : 0);

  const semRedeLista = !st.lista.data && st.lista.isPaused && !st.lista.isError;
  const semRedeCarteira = !st.carteira.data && st.carteira.isPaused && !st.carteira.isError;

  const detalheAtual = detalhe ? st.itens.find((x) => x.id === detalhe.id) ?? detalhe : null;

  const abrirFiltros = () => {
    setRascunhoDe(st.de);
    setRascunhoAte(st.ate);
    setFiltrosAberto(true);
  };

  return (
    <div className="finx-cel">
      <Tela
        nome="fin-cheques"
        topo={
          <Topo
            titulo="Cheques recebidos"
            acoes={podeCriar ? [{ rotulo: "Novo cheque", icone: Plus, aoTocar: () => st.setNovo(true), testid: "novo-cheque" }] : undefined}
          />
        }
      >
        <Pilulas
          rotulo="Visão dos cheques"
          opcoes={[
            { valor: "lista", rotulo: "Lista", testid: "visao-lista" },
            { valor: "carteira", rotulo: "Em carteira por data", testid: "visao-carteira" },
          ]}
          valor={st.visao}
          aoEscolher={(v) => st.setVisao(v)}
        />

        {st.visao === "carteira" ? (
          semRedeCarteira ? (
            <div className="cel-cartao finx-cel-cartao">
              <SemConexao detalhe="Conecte-se à internet para consultar a carteira de cheques." />
              <Button type="button" className="cel-bt" onClick={() => void st.carteira.refetch()}>
                Tentar novamente
              </Button>
            </div>
          ) : (
            <>
              {!st.carteira.isError && st.carteira.data && (
                <TotalDaLista
                  rotulo={`${st.carteira.data.quantidade} ${plural(st.carteira.data.quantidade, "cheque", "cheques")} em carteira`}
                  valor={brl(st.carteira.data.valor)}
                />
              )}
              <div data-testid="cheques-carteira">
                <ListaCelular
                  consulta={st.carteira}
                  oque="a carteira"
                  rotulo="Em carteira por data"
                  itens={st.carteira.data?.dias ?? []}
                  chave={(d) => d.bom_para}
                  vazio={<Empty icon={<Checks className="ic" />} title="Carteira vazia" text="Nenhum cheque aguardando o «bom para»." />}
                  linha={(d) => (
                    <Linha
                      titulo={dataBRd(d.bom_para)}
                      secundaria={`${d.quantidade} ${plural(d.quantidade, "cheque", "cheques")}`}
                      valor={brl(d.valor)}
                      situacao={d.atrasado ? { texto: "Vencido", tom: "perigo" } : undefined}
                      seta
                      aoTocar={() => {
                        st.setDe(d.bom_para);
                        st.setAte(d.bom_para);
                        st.setPage(1);
                        st.setVisao("lista");
                      }}
                      testid="linha-carteira"
                    />
                  )}
                />
              </div>
            </>
          )
        ) : (
          <>
            <BuscaCelular
              rotulo="Buscar cheque"
              valor={st.q}
              aoMudar={st.setQ}
              aoFiltrar={abrirFiltros}
              filtrosAtivos={filtrosAtivos}
              testid="busca-cheque"
            />

            {st.resumo.length > 0 && (
              <Pilulas
                rotulo="Situação dos cheques"
                opcoes={[
                  { valor: "", rotulo: "Todos" },
                  ...st.resumo.map((r) => ({
                    valor: r.status,
                    rotulo: SITUACAO_CHEQUE[r.status]?.rotulo ?? r.status,
                    quantidade: r.quantidade,
                    testid: `resumo-${r.status}`,
                  })),
                ]}
                valor={st.situacao}
                aoEscolher={(v) => {
                  st.setSituacao(st.situacao === v && v !== "" ? "" : v);
                  st.setPage(1);
                }}
              />
            )}

            {!st.lista.isError && st.lista.data && (
              <TotalDaLista
                rotulo={`Total de ${st.lista.data.total} ${plural(st.lista.data.total, "cheque", "cheques")}`}
                valor={brl(st.lista.data.soma)}
              />
            )}

            {semRedeLista ? (
              <div className="cel-cartao finx-cel-cartao">
                <SemConexao detalhe="Conecte-se à internet para consultar os cheques recebidos." />
                <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
                  Tentar novamente
                </Button>
              </div>
            ) : (
              <>
                <ListaCelular
                  consulta={st.lista}
                  oque="os cheques"
                  rotulo="Cheques recebidos"
                  itens={st.itens}
                  chave={(c) => c.id}
                  vazio={
                    st.vazioTotal ? (
                      <div data-testid="cheques-vazio">
                        <Empty
                          icon={<Checks className="ic" />}
                          title="Nenhum cheque recebido"
                          text="Registre o cheque pré-datado do cliente vinculado à parcela a receber."
                          action={
                            podeCriar && (
                              <button type="button" className="btn primary" onClick={() => st.setNovo(true)}>
                                <Plus className="ic" />
                                Novo cheque
                              </button>
                            )
                          }
                        />
                      </div>
                    ) : (
                      <Empty
                        icon={<MagnifyingGlass className="ic" />}
                        title="Nada encontrado"
                        text="Altere os filtros para ver outros cheques."
                        action={
                          <button type="button" className="btn ghost" onClick={st.limpar}>
                            Limpar filtros
                          </button>
                        }
                      />
                    )
                  }
                  linha={(c) => {
                    const s = SITUACAO_CHEQUE[c.status] ?? { rotulo: c.status, tom: "neutro" as const };
                    return (
                      <Linha
                        titulo={`Cheque nº ${c.numero}`}
                        secundaria={
                          <>
                            <span className="finx-cel-l">{c.cliente_nome} · bom para {dataBRd(c.bom_para)}</span>
                            <span className="finx-cel-l">
                              {c.banco} · ag. {c.agencia || "—"} · c/c {c.conta || "—"}
                            </span>
                            {c.status === "devolvido" && c.devolvido_motivo && (
                              <span className="finx-cel-l-perigo">
                                {c.devolucoes > 1 ? `${c.devolucoes} devoluções · ` : ""}
                                {c.devolvido_motivo}
                              </span>
                            )}
                            {c.status === "em_carteira" && c.dias_para_bom_para < 0 && (
                              <span className="finx-cel-l-aviso">
                                bom para vencido há {-c.dias_para_bom_para} {plural(-c.dias_para_bom_para, "dia", "dias")}
                              </span>
                            )}
                          </>
                        }
                        valor={brl(c.valor)}
                        situacao={{ texto: s.rotulo, tom: s.tom }}
                        seta
                        abreDialogo
                        aoTocar={() => setDetalhe(c)}
                        testid="linha-cheque"
                      />
                    );
                  }}
                />
                {!st.lista.isError && st.itens.length > 0 && (
                  <RodapePaginacao
                    pagina={st.page}
                    total={st.lista.data?.total ?? 0}
                    tamanho={st.registrosPorPagina}
                    paginar={st.setPage}
                    nome="cheques"
                    extra={<b className="num">{brl(st.lista.data?.soma)}</b>}
                    botaoClasse="btn ghost"
                    numero
                    esconder="botoes"
                  />
                )}
              </>
            )}
          </>
        )}
      </Tela>

      <FolhaDeFiltros
        aberta={filtrosAberto}
        titulo="Filtrar cheques"
        onFechar={() => setFiltrosAberto(false)}
        onLimpar={() => {
          setRascunhoDe("");
          setRascunhoAte("");
          st.setDe("");
          st.setAte("");
          st.setPage(1);
          setFiltrosAberto(false);
        }}
        onAplicar={() => {
          st.setDe(rascunhoDe);
          st.setAte(rascunhoAte);
          st.setPage(1);
          setFiltrosAberto(false);
        }}
        rotuloAplicar="Aplicar"
      >
        <div className="finx-cel-form">
          <div className="finx-cel-par">
            <Field label="Bom para de">
              <Input type="date" value={rascunhoDe} onChange={(e) => setRascunhoDe(e.target.value)} aria-label="Bom para a partir de" />
            </Field>
            <Field label="Bom para até">
              <Input type="date" value={rascunhoAte} onChange={(e) => setRascunhoAte(e.target.value)} aria-label="Bom para até" />
            </Field>
          </div>
        </div>
      </FolhaDeFiltros>

      {detalheAtual && (
        <Folha
          aberta
          titulo={`Cheque nº ${detalheAtual.numero}`}
          onFechar={() => setDetalhe(null)}
          rodape={
            <div className="finx-cel-acoes-col">
              {podeAgir && detalheAtual.status === "em_carteira" && (
                <Button
                  type="button"
                  className="cel-bt primary alto finx-cel-rodape-cheio"
                  onClick={() => {
                    const alvo = detalheAtual;
                    setDetalhe(null);
                    st.setDepositar(alvo);
                  }}
                  data-testid="cheque-depositar"
                >
                  <Bank className="ic" aria-hidden="true" />
                  Depositar
                </Button>
              )}
              {podeAgir && detalheAtual.status === "depositado" && (
                <Button
                  type="button"
                  className="cel-bt primary alto finx-cel-rodape-cheio"
                  disabled={st.compensando}
                  carregando={st.compensando}
                  onClick={() => void st.compensar(detalheAtual, () => setDetalhe(null))}
                  data-testid="cheque-compensar"
                >
                  <Checks className="ic" aria-hidden="true" />
                  Compensar
                </Button>
              )}
              {podeAgir && detalheAtual.status === "devolvido" && detalheAtual.devolucoes <= 1 && (
                <Button
                  type="button"
                  className="cel-bt primary alto finx-cel-rodape-cheio"
                  disabled={st.reapresentando}
                  carregando={st.reapresentando}
                  onClick={() => void st.reapresentar(detalheAtual, () => setDetalhe(null))}
                  data-testid="cheque-reapresentar"
                >
                  <ArrowUUpLeft className="ic" aria-hidden="true" />
                  Reapresentar
                </Button>
              )}
              <div className="finx-cel-acoes-linha">
                {podeAgir && detalheAtual.status === "em_carteira" && (
                  <Button
                    type="button"
                    className="cel-bt"
                    onClick={() => {
                      const alvo = detalheAtual;
                      setDetalhe(null);
                      st.setRepassar(alvo);
                    }}
                    data-testid="cheque-repassar"
                  >
                    <Handshake className="ic" aria-hidden="true" />
                    Repassar a fornecedor
                  </Button>
                )}
                {podeAgir && (detalheAtual.status === "depositado" || detalheAtual.status === "compensado" || detalheAtual.status === "repassado") && (
                  <Button
                    type="button"
                    className="cel-bt"
                    style={{ color: "var(--danger)" }}
                    onClick={() => {
                      const alvo = detalheAtual;
                      setDetalhe(null);
                      st.setDevolver(alvo);
                    }}
                    data-testid="cheque-devolver"
                  >
                    <ArrowUUpLeft className="ic" aria-hidden="true" />
                    Devolver
                  </Button>
                )}
                {detalheAtual.status === "em_carteira" && podeExcluir && (
                  <Button
                    type="button"
                    className="cel-bt ghost"
                    disabled={st.excluindo}
                    carregando={st.excluindo}
                    style={{ color: "var(--danger)" }}
                    onClick={() => void st.excluir(detalheAtual, () => setDetalhe(null))}
                    data-testid="excluir-cheque"
                  >
                    <Trash className="ic" aria-hidden="true" />
                    Excluir
                  </Button>
                )}
              </div>
            </div>
          }
        >
          <div className="finx-cel-form">
            <div className="finx-cel-valor">{brl(detalheAtual.valor)}</div>
            <dl className="finx-cel-dl">
              <div>
                <dt>Situação</dt>
                <dd>{SITUACAO_CHEQUE[detalheAtual.status]?.rotulo ?? detalheAtual.status}</dd>
              </div>
              <div>
                <dt>Bom para</dt>
                <dd>{dataBRd(detalheAtual.bom_para)}</dd>
              </div>
              <div>
                <dt>Cliente</dt>
                <dd>{detalheAtual.cliente_nome}</dd>
              </div>
              <div>
                <dt>Emitente</dt>
                <dd>{detalheAtual.emitente}</dd>
              </div>
              <div>
                <dt>Banco / agência / conta</dt>
                <dd className="mono">
                  {detalheAtual.banco} · ag. {detalheAtual.agencia || "—"} · c/c {detalheAtual.conta || "—"}
                </dd>
              </div>
              <div>
                <dt>Parcela a receber</dt>
                <dd>
                  <Link to="/financeiro/contas-a-receber/$id" params={{ id: detalheAtual.lancamento_id }}>
                    nº {detalheAtual.lancamento_numero} ({detalheAtual.lancamento_parcela})
                  </Link>
                </dd>
              </div>
              {detalheAtual.conta_financeira_nome && (
                <div>
                  <dt>Conta do depósito</dt>
                  <dd>{detalheAtual.conta_financeira_nome}</dd>
                </div>
              )}
              {detalheAtual.status === "devolvido" && detalheAtual.devolvido_motivo && (
                <div>
                  <dt>Motivo da devolução</dt>
                  <dd className="finx-cel-neg">
                    {detalheAtual.devolucoes > 1 ? `${detalheAtual.devolucoes} devoluções · ` : ""}
                    {detalheAtual.devolvido_motivo}
                  </dd>
                </div>
              )}
            </dl>
          </div>
        </Folha>
      )}

      {st.novo && (
        <NovoChequeFolha
          onClose={() => st.setNovo(false)}
          onDone={() => {
            st.setNovo(false);
            st.recarregar();
          }}
        />
      )}
      {st.depositar && (
        <DepositarFolha
          cheque={st.depositar}
          onClose={() => st.setDepositar(null)}
          onDone={() => {
            st.setDepositar(null);
            st.recarregar();
          }}
        />
      )}
      {st.devolver && (
        <DevolverFolha
          cheque={st.devolver}
          onClose={() => st.setDevolver(null)}
          onDone={() => {
            st.setDevolver(null);
            st.recarregar();
          }}
        />
      )}
      {st.repassar && (
        <RepassarFolha
          cheque={st.repassar}
          onClose={() => st.setRepassar(null)}
          onDone={() => {
            st.setRepassar(null);
            st.recarregar();
          }}
        />
      )}
      {st.confirmNode}
    </div>
  );
}

function NovoChequeFolha({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const form = useNovoCheque(onDone, onClose);
  const guarda = useFecharComPergunta(form.sujo, form.fechar);
  const { cliente, setCliente, parcela, setParcela, f, set, erros, parcelas, abertas, escolhida } = form;
  return (
    <>
      <Folha
        aberta
        titulo="Novo cheque recebido"
        onFechar={guarda.pedir}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={form.salvar} disabled={form.salvando} carregando={form.salvando} data-testid="cheque-salvar">
              Registrar
            </Button>
          </div>
        }
      >
        <span ref={guarda.ref} hidden />
        <div className="finx-cel-form">
          <Field como="grupo" label="Cliente" req error={erros.cliente_id}>
            <div className="finx-cel-entidade">
              <EntidadeEscolhida
                tipo="cliente"
                escolhida={cliente}
                onPick={(p) => setCliente({ id: p.id, nome: p.nome })}
                onLimpar={() => {
                  setCliente(null);
                  setParcela("");
                }}
                rotulo="Alterar cliente"
                espalhado
              />
            </div>
          </Field>
          <Field label="Parcela a receber" req error={erros.lancamento_id} hint={escolhida ? `Saldo em aberto: ${brl(escolhida.saldo)}` : undefined}>
            <Select
              value={parcela}
              onChange={(e) => setParcela(e.target.value)}
              placeholder={cliente ? (abertas.length ? "Selecione a parcela" : parcelas.isError ? "Não foi possível carregar as parcelas" : "Nenhuma parcela em aberto") : "Selecione o cliente primeiro"}
              disabled={!cliente}
              data-testid="cheque-parcela"
              options={abertas.map((l) => ({ value: l.id, label: `nº ${l.numero} · ${l.descricao} (${l.parcela}/${l.parcelas}) · vence ${dataBRd(l.vencimento)} · ${brl(l.saldo)}` }))}
            />
          </Field>
          <div className="finx-cel-par">
            <Field label="Nº do cheque" req error={erros.numero}>
              <Input inputMode="numeric" value={f.numero} onChange={(e) => set("numero", e.target.value)} data-testid="cheque-numero" />
            </Field>
            <Field label="Banco" req error={erros.banco}>
              <Input value={f.banco} onChange={(e) => set("banco", e.target.value)} placeholder="Código ou nome" data-testid="cheque-banco" />
            </Field>
          </div>
          <div className="finx-cel-par">
            <Field label="Agência" error={erros.agencia}>
              <Input inputMode="numeric" value={f.agencia} onChange={(e) => set("agencia", e.target.value)} />
            </Field>
            <Field label="Conta" error={erros.conta}>
              <Input value={f.conta} onChange={(e) => set("conta", e.target.value)} />
            </Field>
          </div>
          <Field label="Emitente" req error={erros.emitente}>
            <Input value={f.emitente} onChange={(e) => set("emitente", e.target.value)} placeholder="Assinante do cheque" data-testid="cheque-emitente" />
          </Field>
          <div className="finx-cel-par">
            <Field label="Valor" req error={erros.valor}>
              <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} data-testid="cheque-valor" />
            </Field>
            <Field label="Bom para" req error={erros.bom_para}>
              <Input type="date" value={f.bom_para} onChange={(e) => set("bom_para", e.target.value)} data-testid="cheque-bom-para" />
            </Field>
          </div>
        </div>
      </Folha>
      {guarda.node}
    </>
  );
}

function DepositarFolha({ cheque, onClose, onDone }: { cheque: Cheque; onClose: () => void; onDone: () => void }) {
  const form = useDepositarCheque(cheque, onDone, onClose, true);
  const guarda = useFecharComPergunta(form.sujo, form.fechar);
  return (
    <>
      <Folha
        aberta
        titulo={`Depositar o cheque nº ${cheque.numero}`}
        onFechar={guarda.pedir}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={form.depositar} disabled={form.depositando} carregando={form.depositando} data-testid="cheque-depositar-ok">
              Depositar
            </Button>
          </div>
        }
      >
        <span ref={guarda.ref} hidden />
        <div className="finx-cel-form">
          <p className="finx-cel-mudo">
            {cheque.cliente_nome} · {brl(cheque.valor)} · bom para {dataBRd(cheque.bom_para)}
          </p>
          <ErroApoio consultas={[[form.contas, OQUE.contas]]} />
          <Field label="Conta do depósito" req error={form.erro}>
            <Select
              value={form.conta}
              onChange={(e) => form.setConta(e.target.value)}
              placeholder="Selecione a conta"
              options={(form.contas.data?.items ?? []).map((c) => ({ value: c.id, label: c.nome }))}
              data-testid="cheque-conta"
            />
          </Field>
          <Field label="Dia do depósito">
            <Input type="date" value={form.data} onChange={(e) => form.setData(e.target.value)} />
          </Field>
        </div>
      </Folha>
      {guarda.node}
      {form.confirmNode}
    </>
  );
}

function DevolverFolha({ cheque, onClose, onDone }: { cheque: Cheque; onClose: () => void; onDone: () => void }) {
  const form = useDevolverCheque(cheque, onDone, onClose);
  const guarda = useFecharComPergunta(form.sujo, form.fechar);
  return (
    <>
      <Folha
        aberta
        titulo={`Devolver o cheque nº ${cheque.numero}`}
        onFechar={guarda.pedir}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt danger alto" onClick={form.executar} disabled={form.ocupado} carregando={form.ocupado} aria-busy={form.ocupado} data-testid="cheque-devolver-ok">
              Devolver
            </Button>
          </div>
        }
      >
        <span ref={guarda.ref} hidden />
        <div className="finx-cel-form">
          <p className="finx-cel-mudo">A baixa da parcela é estornada (fica no histórico) e o cliente recebe um alerta, exibido na próxima venda.</p>
          <Field label="Motivo" req error={form.erro}>
            <Input value={form.motivo} onChange={(e) => form.setMotivo(e.target.value)} placeholder="Ex.: 11 sem fundos" maxLength={300} data-testid="cheque-motivo" />
          </Field>
          <Field label="Dia da devolução">
            <Input type="date" value={form.data} onChange={(e) => form.setData(e.target.value)} />
          </Field>
        </div>
      </Folha>
      {guarda.node}
    </>
  );
}

function RepassarFolha({ cheque, onClose, onDone }: { cheque: Cheque; onClose: () => void; onDone: () => void }) {
  const form = useRepassarCheque(cheque, onDone, onClose);
  const guarda = useFecharComPergunta(form.sujo, form.fechar);
  return (
    <>
      <Folha
        aberta
        titulo={`Repassar o cheque nº ${cheque.numero}`}
        onFechar={guarda.pedir}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={form.executar} disabled={form.ocupado} carregando={form.ocupado} aria-busy={form.ocupado} data-testid="cheque-repassar-ok">
              Repassar
            </Button>
          </div>
        }
      >
        <span ref={guarda.ref} hidden />
        <div className="finx-cel-form">
          <p className="finx-cel-mudo">
            O cheque de {brl(cheque.valor)} quita a conta a pagar do fornecedor e a parcela do cliente. Só aparecem contas com saldo para o valor do cheque.
          </p>
          <Field como="grupo" label="Fornecedor" req>
            <div className="finx-cel-entidade">
              <EntidadeEscolhida
                tipo="fornecedor"
                escolhida={form.forn}
                onPick={(p) => form.setForn({ id: p.id, nome: p.nome })}
                onLimpar={() => {
                  form.setForn(null);
                  form.setConta("");
                }}
                rotulo="Alterar fornecedor"
                espalhado
              />
            </div>
          </Field>
          <Field label="Conta a pagar" req error={form.erro}>
            <Select
              value={form.conta}
              onChange={(e) => form.setConta(e.target.value)}
              disabled={!form.forn}
              placeholder={form.forn ? (form.abertas.length ? "Selecione a conta" : form.contas.isError ? "Não foi possível carregar as contas" : "Nenhuma conta com saldo suficiente") : "Selecione o fornecedor primeiro"}
              options={form.abertas.map((l) => ({ value: l.id, label: `nº ${l.numero} · ${l.descricao} · vence ${dataBRd(l.vencimento)} · saldo ${brl(l.saldo)}` }))}
              data-testid="cheque-conta-pagar"
            />
          </Field>
          <Field label="Dia do repasse">
            <Input type="date" value={form.data} onChange={(e) => form.setData(e.target.value)} />
          </Field>
        </div>
      </Folha>
      {guarda.node}
      {form.gerenteNode}
    </>
  );
}
