// Crédito do cliente no celular (CEL-13B): saldo total, busca direta de cliente, lista de clientes com crédito,
// tela de extrato do cliente (molde `conta`) com devolução (idempotente + gerente), cancelamento e desfazimento protegidos.
import type { Schemas } from "@nitrous/api-client";
import { HandCoins, Plus } from "@phosphor-icons/react";
import { useRef } from "react";
import { brl } from "../../../lib/format";
import { parseNum } from "../../../lib/numeros";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { ListaCelular, TotalDaLista } from "../../../ui/celular/ListaCelular";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio } from "../../../ui/ErroCarregar";
import { useLayer } from "../../../ui/layers";
import { Button, Empty, Field, Input, Select } from "../../../ui/ui";
import { BuscaEntidade, dataBRd, EntidadeEscolhida, OQUE, type EntidadeSel } from "../comum";
import {
  ROTULO_CREDITO,
  useAdiantamentoClienteForm,
  useCreditoCliente,
  useDevolverCredito,
} from "../credito-cliente-regras";
import "./fin-extras-celular.css";

/**
 * «Voltar» e «Esc» no extrato retornam à lista. É um componente à parte, montado antes das folhas: quando a tela remonta inteira (girar o
 * aparelho), o efeito do pai roda depois do efeito dos filhos, e a camada do extrato ficaria por cima da folha aberta.
 */
function CamadaDoExtrato({ aoVoltar }: { aoVoltar: () => void }) {
  const ref = useRef<HTMLSpanElement>(null);
  useLayer(true, ref, aoVoltar, false, true);
  return <span ref={ref} hidden />;
}

export default function CreditoClienteCelular() {
  const st = useCreditoCliente(true);

  const semRedeLista = !st.lista.data && st.lista.isPaused && !st.lista.isError;
  const semRedeExtrato = !st.extrato.data && st.extrato.isPaused && !st.extrato.isError;

  return (
    <div className="finx-cel">
      {st.cliente && <CamadaDoExtrato aoVoltar={() => st.setCliente(null)} />}
      {!st.cliente ? (
        <Tela
          nome="fin-credito-cliente"
          topo={
            <Topo
              titulo="Crédito do cliente"
              acoes={st.podeNovo ? [{ rotulo: "Registrar adiantamento", icone: Plus, aoTocar: () => st.setNovo(true), testid: "novo-adiantamento" }] : undefined}
            />
          }
        >
          {!st.lista.isError && st.lista.data && (
            <p className="cel-total" data-testid="credito-total">
              <span>Saldo total em créditos</span>
              <strong>{brl(st.lista.data.saldo_total)}</strong>
            </p>
          )}

          <section className="cel-cartao finx-cel-cartao">
            <h2>Consultar extrato de um cliente</h2>
            <BuscaEntidade tipo="cliente" onPick={st.setCliente} />
          </section>

          <Secao titulo="Clientes com crédito">
            {semRedeLista ? (
              <div className="cel-cartao finx-cel-cartao">
                <SemConexao detalhe="Conecte-se à internet para consultar os créditos dos clientes." />
                <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
                  Tentar novamente
                </Button>
              </div>
            ) : (
              <ListaCelular
                consulta={st.lista}
                oque="os créditos dos clientes"
                rotulo="Clientes com crédito"
                itens={st.clientes}
                chave={(c) => c.cliente_id}
                vazio={<Empty icon={<HandCoins className="ic" />} title="Nenhum cliente com crédito" text="Adiantamentos e excedentes recebidos dos clientes aparecem aqui." />}
                linha={(c) => (
                  <Linha
                    titulo={c.cliente_nome}
                    secundaria="Ver extrato"
                    valor={brl(c.saldo)}
                    seta
                    aoTocar={() => st.setCliente({ id: c.cliente_id, nome: c.cliente_nome, tipo: "cliente" })}
                    testid="linha-credito-cliente"
                  />
                )}
              />
            )}
          </Secao>
        </Tela>
      ) : (
        <Tela
          nome={`fin-credito-cliente:${st.cliente.id}`}
          topo={<Topo titulo={st.cliente.nome} subtitulo="Extrato do crédito" aoVoltar={() => st.setCliente(null)} />}
          rodape={
            st.podeNovo ? (
              <RodapeTarefa
                acao={{
                  rotulo: "Registrar adiantamento",
                  icone: Plus,
                  aoTocar: () => {
                    st.setNovo(true);
                  },
                  testid: "novo-adiantamento",
                }}
              />
            ) : undefined
          }
        >
          <section className="cel-cartao finx-cel-cartao">
            {!st.extrato.isError && st.extrato.data && (
              <>
                <span className="finx-cel-mudo">Saldo disponível</span>
                <div className="finx-cel-valor" data-testid="extrato-saldo">
                  {brl(st.extrato.data.saldo)}
                </div>
              </>
            )}
            <div className="finx-cel-acoes-linha">
              <Button type="button" className="cel-bt" onClick={() => st.setCliente(null)}>
                Alterar cliente
              </Button>
            </div>
          </section>

          <AvisoAtualizar q={st.extrato} />
          {semRedeExtrato ? (
            <div className="cel-cartao finx-cel-cartao">
              <SemConexao detalhe="Conecte-se à internet para consultar o extrato do crédito." />
              <Button type="button" className="cel-bt" onClick={() => void st.extrato.refetch()}>
                Tentar novamente
              </Button>
            </div>
          ) : (
            <CorpoDaLista
              q={st.extrato}
              oque="o extrato do crédito"
              vazio={(st.extrato.data?.linhas ?? []).length === 0 ? <Empty icon={<HandCoins className="ic" />} title="Este cliente ainda não tem crédito" /> : null}
            >
              {() => {
                const dados = st.extrato.data;
                if (!dados) return null;
                const devolverLista =
                  st.can("financeiro.baixar") && st.can("financeiro.pagar.criar")
                    ? dados.creditos.filter((c) => !c.cancelado_em && parseNum(c.saldo) > 0)
                    : [];
                const cancelarLista = st.can("financeiro.baixar")
                  ? dados.creditos.filter((c) => !c.cancelado_em && parseNum(c.utilizado) === 0 && parseNum(c.devolvido) === 0)
                  : [];
                return (
                  <>
                    {(devolverLista.length > 0 || cancelarLista.length > 0) && (
                      <Secao titulo="Ações sobre créditos ativos">
                        <div className="cel-cartao finx-cel-cartao">
                          {devolverLista.map((c) => (
                            <div className="finx-fatura-item" key={`dev-${c.id}`}>
                              <p className="finx-cel-mudo">
                                {ROTULO_CREDITO[c.origem]} de {brl(c.valor)} em {dataBRd(c.data)}: sobram <b>{brl(c.saldo)}</b>.
                              </p>
                              <div className="finx-cel-acoes-linha">
                                <Button type="button" className="cel-bt" onClick={() => st.setDevolver(c)} data-testid="devolver-credito">
                                  Restituir em dinheiro
                                </Button>
                              </div>
                            </div>
                          ))}
                          {cancelarLista.map((c) => (
                            <div className="finx-fatura-item" key={`can-${c.id}`}>
                              <p className="finx-cel-mudo">
                                {ROTULO_CREDITO[c.origem]} de {brl(c.valor)} em {dataBRd(c.data)} ainda não foi usado.
                              </p>
                              <div className="finx-cel-acoes-linha">
                                <Button type="button" className="cel-bt ghost" style={{ color: "var(--danger)" }} disabled={st.cancelando} carregando={st.cancelando} onClick={() => void st.cancelar(c)}>
                                  Cancelar crédito
                                </Button>
                              </div>
                            </div>
                          ))}
                        </div>
                      </Secao>
                    )}

                    <Secao titulo="Movimentações">
                      <TotalDaLista rotulo="Lançamentos no extrato" valor={String(dados.linhas.length)} />
                      <div className="cel-cartao">
                        {dados.linhas.map((l, i) => (
                          <div className="finx-aux-item" key={i} data-testid="linha-extrato-credito">
                            <div className="finx-fatura-item-topo">
                              <strong>{ROTULO_CREDITO[l.tipo] ?? l.tipo}</strong>
                              <span className="num">
                                {parseNum(l.valor) > 0 ? "+" : ""}
                                {brl(l.valor)}
                              </span>
                            </div>
                            <p className="finx-cel-mudo">
                              {dataBRd(l.data)} · saldo após {brl(l.saldo_apos)}
                            </p>
                            {l.descricao && <p className="finx-cel-mudo">{l.descricao}</p>}
                            {l.tipo === "devolucao" && !l.desfeita && l.devolucao_id && st.can("financeiro.baixar") && (
                              <div className="finx-cel-acoes-linha">
                                <Button
                                  type="button"
                                  className="cel-bt ghost"
                                  disabled={st.desfazendo}
                                  carregando={st.desfazendo}
                                  onClick={() => {
                                    const c = dados.creditos.find((x) => x.id === l.credito_id);
                                    if (c) void st.desfazer(l.devolucao_id ?? "", c);
                                  }}
                                  data-testid="desfazer-devolucao"
                                >
                                  Desfazer
                                </Button>
                              </div>
                            )}
                          </div>
                        ))}
                      </div>
                    </Secao>
                  </>
                );
              }}
            </CorpoDaLista>
          )}
        </Tela>
      )}

      {st.novo && (
        <AdiantamentoClienteFolha
          inicial={st.cliente}
          onClose={() => st.setNovo(false)}
          onDone={(c) => {
            st.setNovo(false);
            st.setCliente(c);
            st.recarregar();
          }}
        />
      )}
      {st.devolver && (
        <DevolverCreditoFolha
          credito={st.devolver}
          onClose={() => st.setDevolver(null)}
          onDone={() => {
            st.setDevolver(null);
            st.recarregar();
          }}
        />
      )}
      {st.confirmNode}
    </div>
  );
}

function DevolverCreditoFolha({ credito, onClose, onDone }: { credito: Schemas["CreditoCliente"]; onClose: () => void; onDone: () => void }) {
  const form = useDevolverCredito(credito, onDone, onClose);
  const guarda = useFecharComPergunta(form.sujo, form.fechar);
  return (
    <>
      <Folha
        aberta
        titulo="Restituir adiantamento em dinheiro"
        onFechar={guarda.pedir}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={form.executar} disabled={form.ocupado} carregando={form.ocupado} aria-busy={form.ocupado} data-testid="confirmar-devolucao">
              Devolver
            </Button>
          </div>
        }
      >
        <span ref={guarda.ref} hidden />
        <div className="finx-cel-form">
          <p className="finx-cel-mudo">
            {credito.cliente_nome} · saldo do crédito <b className="num">{brl(credito.saldo)}</b>
          </p>
          {form.erros._ && <div className="note warn">{form.erros._}</div>}
          <ErroApoio consultas={[[form.contas, OQUE.contas]]} />
          <div className="finx-cel-par">
            <Field label="Valor a devolver (R$)" req error={form.erros.valor}>
              <Input inputMode="decimal" value={form.f.valor} onChange={(e) => form.set("valor", e.target.value)} />
            </Field>
            <Field label="Data da saída" req error={form.erros.data} hint="Não pode cair em período fechado">
              <Input type="date" value={form.f.data} onChange={(e) => form.set("data", e.target.value)} />
            </Field>
          </div>
          <Field label="Conta bancária" error={form.erros.conta_bancaria_id} hint="Vazio = a da forma de pagamento">
            <Select
              value={form.f.conta}
              onChange={(e) => form.set("conta", e.target.value)}
              placeholder="A da forma"
              options={(form.contas.data?.items ?? []).filter((x) => x.ativo).map((x) => ({ value: x.id, label: x.nome }))}
            />
          </Field>
          <Field label="Observação">
            <Input value={form.f.obs} onChange={(e) => form.set("obs", e.target.value)} />
          </Field>
        </div>
      </Folha>
      {guarda.node}
      {form.gerenteNode}
    </>
  );
}

function AdiantamentoClienteFolha({ inicial, onClose, onDone }: { inicial: EntidadeSel | null; onClose: () => void; onDone: (c: EntidadeSel) => void }) {
  const form = useAdiantamentoClienteForm(inicial, onDone, onClose);
  const guarda = useFecharComPergunta(form.sujo, form.fechar);
  return (
    <>
      <Folha
        aberta
        titulo="Registrar adiantamento"
        onFechar={guarda.pedir}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={form.executar} disabled={form.ocupado} carregando={form.ocupado} aria-busy={form.ocupado} data-testid="confirmar-adiantamento">
              Registrar
            </Button>
          </div>
        }
      >
        <span ref={guarda.ref} hidden />
        <div className="finx-cel-form">
          {form.erros._ && <div className="note warn">{form.erros._}</div>}
          <ErroApoio
            consultas={[
              [form.contas, OQUE.contas],
              [form.formas, OQUE.formas],
            ]}
          />
          <Field como="grupo" label="Cliente" req error={form.erros.cliente_id}>
            <div className="finx-cel-entidade">
              <EntidadeEscolhida tipo="cliente" escolhida={form.cli} onPick={form.setCli} onLimpar={() => form.setCli(null)} rotulo="Alterar cliente" espalhado />
            </div>
          </Field>
          <div className="finx-cel-par">
            <Field label="Valor recebido (R$)" req error={form.erros.valor}>
              <Input inputMode="decimal" value={form.f.valor} onChange={(e) => form.set("valor", e.target.value)} placeholder="0,00" data-testid="adiantamento-valor" />
            </Field>
            <Field label="Data do recebimento" req error={form.erros.data} hint="Não pode cair em período fechado">
              <Input type="date" value={form.f.data} onChange={(e) => form.set("data", e.target.value)} />
            </Field>
          </div>
          <Field label="Conta bancária" error={form.erros.conta_bancaria_id} hint="Vazio = a da forma de pagamento">
            <Select
              value={form.f.conta}
              onChange={(e) => form.set("conta", e.target.value)}
              placeholder="A da forma"
              options={(form.contas.data?.items ?? [])
                .filter((x) => x.ativo && (!form.lojaId || x.loja_ids.length === 0 || x.loja_ids.includes(form.lojaId)))
                .map((x) => ({ value: x.id, label: x.nome }))}
            />
          </Field>
          <Field label="Forma de pagamento" error={form.erros.forma_pagamento_id}>
            <Select
              value={form.f.forma}
              onChange={(e) => form.set("forma", e.target.value)}
              placeholder="A primeira de recebimento"
              options={(form.formas.data ?? []).filter((x) => x.ativo && x.disponivel_em !== "pagar").map((x) => ({ value: x.id, label: x.nome }))}
            />
          </Field>
          <Field label="Observação">
            <Input value={form.f.obs} onChange={(e) => form.set("obs", e.target.value)} />
          </Field>
        </div>
      </Folha>
      {guarda.node}
    </>
  );
}
