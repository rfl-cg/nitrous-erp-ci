// Cartões de crédito da empresa no celular (CEL-13B): cartões com limite/uso, faturas filtráveis por cartão,
// folha da fatura (molde `conta`) com fechamento, pagamento, estorno e edição, reaproveitando `cartoes-regras.ts`.
import { CreditCard, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { brl, digits } from "../../../lib/format";
import { OQUE } from "../../../lib/nomes-apoio";
import { porcentagem } from "../../../lib/numeros";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { ListaCelular } from "../../../ui/celular/ListaCelular";
import { Pilulas } from "../../../ui/celular/Pilulas";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { ErroApoio, ErroCarregar, erroDoDetalhe } from "../../../ui/ErroCarregar";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, Input, Select, Spinner } from "../../../ui/ui";
import { contasDoPlano, dataBRd } from "../comum";
import {
  mesDaRef,
  STATUS_FATURA,
  useCartaoForm,
  useCartoes,
  useCompraCartaoForm,
  useEditarItemForm,
  useEstornoItemForm,
  useFaturaDetalhe,
  type Cartao,
  type FaturaItem,
} from "../cartoes-regras";
import "./fin-extras-celular.css";

export default function CartoesCelular() {
  const st = useCartoes();
  const podeCriar = st.can("financeiro.auxiliares.criar");
  const semRedeCartoes = !st.cartoes.data && st.cartoes.isPaused && !st.cartoes.isError;
  const semRedeFaturas = !st.faturas.data && st.faturas.isPaused && !st.faturas.isError;

  return (
    <div className="finx-cel">
      <Tela
        nome="fin-cartoes"
        topo={
          <Topo
            titulo="Cartões de crédito"
            acoes={podeCriar ? [{ rotulo: "Novo cartão", icone: Plus, aoTocar: () => st.setEditar("novo"), testid: "novo-cartao" }] : undefined}
          />
        }
      >
        <Secao titulo="Cartões">
          {semRedeCartoes ? (
            <div className="cel-cartao finx-cel-cartao">
              <SemConexao detalhe="Conecte-se à internet para consultar os cartões." />
              <Button type="button" className="cel-bt" onClick={() => void st.cartoes.refetch()}>
                Tentar novamente
              </Button>
            </div>
          ) : (
            <CorpoDaLista
              q={st.cartoes}
              oque="os cartões"
              vazio={
                st.lista.length === 0 ? (
                  <Empty
                    icon={<CreditCard className="ic" />}
                    title="Nenhum cartão cadastrado"
                    text="Cadastre o cartão da empresa com o dia de fechamento, o de vencimento e o limite."
                    action={
                      podeCriar && (
                        <button type="button" className="btn primary" onClick={() => st.setEditar("novo")}>
                          Novo cartão
                        </button>
                      )
                    }
                  />
                ) : null
              }
            >
              <div className="finx-cel-form">
                {st.lista.map((c) => {
                  const limite = Number(c.limite);
                  const razao = limite > 0 ? Math.min(1, Number(c.limite_usado) / limite) : 0;
                  return (
                    <article className="cel-cartao finx-cel-cartao" key={c.id} data-testid="cartao-card">
                      <div className="finx-cartao-cab">
                        <h3>
                          {c.nome} {!c.ativo && <span className="status sit-cinza">Inativo</span>}
                        </h3>
                        <span className="finx-cel-mudo">
                          Fecha dia {c.dia_fechamento} · vence dia {c.dia_vencimento}
                        </span>
                      </div>
                      {limite > 0 ? (
                        <>
                          <div className="finx-cartao-barra" role="img" aria-label={`Limite usado: ${porcentagem(razao)}`}>
                            <span style={{ width: `${razao * 100}%` }} />
                          </div>
                          <div className="finx-cartao-vals">
                            <span>
                              Usado <b>{brl(c.limite_usado)}</b>
                            </span>
                            <span>
                              Disponível <b data-testid="limite-disponivel">{brl(c.limite_disponivel)}</b>
                            </span>
                          </div>
                        </>
                      ) : (
                        <p className="finx-cel-mudo">
                          Sem limite definido. Em uso: <b className="num">{brl(c.limite_usado)}</b>
                        </p>
                      )}
                      <div className="finx-cel-acoes-linha">
                        {st.can("financeiro.pagar.criar") && c.ativo && (
                          <Button type="button" className="cel-bt primary" onClick={() => st.setCompra(c)} data-testid="lancar-compra">
                            Lançar compra
                          </Button>
                        )}
                        {st.can("financeiro.auxiliares.editar") && (
                          <Button type="button" className="cel-bt" onClick={() => st.setEditar(c)}>
                            Editar
                          </Button>
                        )}
                      </div>
                    </article>
                  );
                })}
              </div>
            </CorpoDaLista>
          )}
        </Secao>

        <Secao titulo="Faturas">
          {st.lista.length > 1 && (
            <Pilulas
              rotulo="Filtrar por cartão"
              opcoes={[{ valor: "", rotulo: "Todos" }, ...st.lista.map((c) => ({ valor: c.id, rotulo: c.nome }))]}
              valor={st.filtro}
              aoEscolher={st.setFiltro}
            />
          )}
          {semRedeFaturas ? (
            <div className="cel-cartao finx-cel-cartao">
              <SemConexao detalhe="Conecte-se à internet para consultar as faturas." />
              <Button type="button" className="cel-bt" onClick={() => void st.faturas.refetch()}>
                Tentar novamente
              </Button>
            </div>
          ) : (
            <ListaCelular
              consulta={st.faturas}
              oque="as faturas"
              rotulo="Faturas do cartão"
              itens={st.itensFaturas}
              chave={(f) => f.id}
              vazio={<Empty icon={<CreditCard className="ic" />} title="Nenhuma fatura ainda" text="A primeira compra lançada no cartão abre a fatura." />}
              linha={(f) => {
                const s = STATUS_FATURA[f.status] ?? { rotulo: f.status, tom: "neutro" as const };
                return (
                  <Linha
                    titulo={`Fatura ${mesDaRef(f.ref)}`}
                    secundaria={`${f.cartao_nome} · fecha ${dataBRd(f.fechamento)} · vence ${dataBRd(f.vencimento)}`}
                    valor={brl(f.total)}
                    situacao={{ texto: s.rotulo, tom: s.tom }}
                    seta
                    abreDialogo
                    aoTocar={() => st.setFatura(f.id)}
                    testid="linha-fatura"
                  />
                );
              }}
            />
          )}
        </Secao>
      </Tela>

      {st.editar && (
        <CartaoFolha
          inicial={st.editar === "novo" ? null : st.editar}
          onClose={() => st.setEditar(null)}
          onSaved={() => {
            st.setEditar(null);
            st.recarregar();
          }}
        />
      )}
      {st.compra && (
        <CompraFolha
          cartao={st.compra}
          onClose={() => st.setCompra(null)}
          onSaved={() => {
            st.setCompra(null);
            st.recarregar();
          }}
        />
      )}
      {st.fatura && <FaturaFolha id={st.fatura} onClose={() => st.setFatura(null)} onChanged={st.recarregar} />}
    </div>
  );
}

function CartaoFolha({ inicial, onClose, onSaved }: { inicial: Cartao | null; onClose: () => void; onSaved: () => void }) {
  const form = useCartaoForm(inicial, onSaved, onClose);
  const guarda = useFecharComPergunta(form.sujo, form.fechar);
  const { f, set, erros } = form;
  return (
    <>
      <Folha
        aberta
        titulo={inicial ? "Editar cartão" : "Novo cartão"}
        onFechar={guarda.pedir}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={form.executar} disabled={form.ocupado} carregando={form.ocupado} data-testid="salvar-cartao">
              {inicial ? "Atualizar" : "Cadastrar"}
            </Button>
          </div>
        }
      >
        <span ref={guarda.ref} hidden />
        <div className="finx-cel-form">
          <ErroApoio consultas={[[form.contas, OQUE.contas]]} />
          {erros._ && <div className="note warn">{erros._}</div>}
          <Field label="Nome do cartão" req error={erros.nome}>
            <Input value={f.nome} onChange={(e) => set("nome", e.target.value)} data-testid="cartao-nome" />
          </Field>
          <div className="finx-cel-par">
            <Field label="Dia do fechamento" req error={erros.dia_fechamento} hint="Mês sem esse dia fecha no último dia">
              <Input inputMode="numeric" value={f.fecha} onChange={(e) => set("fecha", digits(e.target.value, 2))} data-testid="cartao-fecha" />
            </Field>
            <Field label="Dia do vencimento" req error={erros.dia_vencimento} hint="Antes do fechamento, é lançado no mês seguinte">
              <Input inputMode="numeric" value={f.vence} onChange={(e) => set("vence", digits(e.target.value, 2))} data-testid="cartao-vence" />
            </Field>
          </div>
          <Field label="Limite (R$)" error={erros.limite} hint="Vazio = sem controle de limite">
            <Input inputMode="decimal" value={f.limite} onChange={(e) => set("limite", e.target.value)} data-testid="cartao-limite" />
          </Field>
          <Field label="Conta que paga a fatura" error={erros.conta_pagamento_id} hint="Sugerida no momento do pagamento">
            <Select
              value={f.conta}
              onChange={(e) => set("conta", e.target.value)}
              placeholder="Selecionar no pagamento"
              options={(form.contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
            />
          </Field>
          {inicial && (
            <Field label="Situação">
              <Select
                value={f.ativo ? "1" : "0"}
                onChange={(e) => set("ativo", e.target.value === "1")}
                options={[
                  { value: "1", label: "Ativo" },
                  { value: "0", label: "Inativo" },
                ]}
              />
            </Field>
          )}
        </div>
      </Folha>
      {guarda.node}
    </>
  );
}

function CompraFolha({ cartao, onClose, onSaved }: { cartao: Cartao; onClose: () => void; onSaved: () => void }) {
  const form = useCompraCartaoForm(cartao, onSaved, onClose);
  const guarda = useFecharComPergunta(form.sujo, form.fechar);
  const { f, set, erros } = form;
  return (
    <>
      <Folha
        aberta
        titulo={`Lançar compra no cartão ${cartao.nome}`}
        onFechar={guarda.pedir}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={form.executar} disabled={form.ocupado} carregando={form.ocupado} data-testid="salvar-compra">
              Lançar
            </Button>
          </div>
        }
      >
        <span ref={guarda.ref} hidden />
        <div className="finx-cel-form">
          <ErroApoio
            consultas={[
              [form.plano, OQUE.plano],
              [form.centros, OQUE.centros],
            ]}
          />
          {erros._ && <div className="note warn">{erros._}</div>}
          <div className="finx-cel-par">
            <Field label="Data da compra" req error={erros.data} hint="Após o fechamento, vai para a fatura seguinte">
              <Input type="date" value={f.data} onChange={(e) => set("data", e.target.value)} />
            </Field>
            <Field label="Valor (R$)" req error={erros.valor}>
              <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} placeholder="0,00" data-testid="compra-valor" />
            </Field>
          </div>
          <Field label="Parcelas" error={erros.parcelas} hint="Distribuído pelas faturas seguintes (n/N)">
            <Input inputMode="numeric" value={f.parcelas} onChange={(e) => set("parcelas", digits(e.target.value, 2))} data-testid="compra-parcelas" />
          </Field>
          <Field label="Descrição" req error={erros.descricao}>
            <Input value={f.descricao} onChange={(e) => set("descricao", e.target.value)} data-testid="compra-descricao" />
          </Field>
          <Field label="Plano de contas" req error={erros.plano_conta_id}>
            <SelectBusca
              value={f.plano}
              onChange={(e) => set("plano", e.target.value)}
              placeholder="Selecione"
              options={contasDoPlano(form.plano.data, "pagar").map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))}
              data-testid="compra-plano"
            />
          </Field>
          <Field label="Centro de custo" error={erros.centro_custo_id}>
            <Select
              value={f.centro}
              onChange={(e) => set("centro", e.target.value)}
              placeholder="Nenhum"
              options={(form.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
            />
          </Field>
        </div>
      </Folha>
      {guarda.node}
    </>
  );
}

function FaturaFolha({ id, onClose, onChanged }: { id: string; onClose: () => void; onChanged: () => void }) {
  const st = useFaturaDetalhe(id, onChanged, true);
  const f = st.f;
  const fechar = () => (st.limpar(), onClose());
  const s = f ? STATUS_FATURA[f.status] ?? { rotulo: f.status, cor: "cinza" } : null;
  return (
    <>
      <Folha
        aberta
        titulo={f ? `Fatura ${f.cartao_nome} ${mesDaRef(f.ref)}` : "Fatura"}
        onFechar={fechar}
        rodape={
          f && (
            <div className="finx-cel-acoes-col">
              {st.can("financeiro.pagar.editar") && f.status === "aberta" && (
                <Button type="button" className="cel-bt primary alto finx-cel-rodape-cheio" onClick={() => st.executarAgir("fechar")} disabled={st.agindo} carregando={st.agindo} data-testid="fechar-fatura">
                  Fechar fatura
                </Button>
              )}
              {st.can("financeiro.baixar") && f.status === "fechada" && !st.pagando && (
                <Button type="button" className="cel-bt primary alto finx-cel-rodape-cheio" onClick={() => st.setPagando(true)} data-testid="pagar-fatura">
                  Pagar fatura
                </Button>
              )}
              <div className="finx-cel-acoes-linha">
                {st.can("financeiro.pagar.editar") && f.status === "fechada" && (
                  <Button type="button" className="cel-bt" onClick={() => st.executarAgir("reabrir")} disabled={st.agindo} carregando={st.agindo} data-testid="reabrir-fatura">
                    Reabrir
                  </Button>
                )}
                <Button type="button" className="cel-bt ghost" onClick={fechar}>
                  Fechar janela
                </Button>
              </div>
            </div>
          )
        }
      >
        {!f ? (
          erroDoDetalhe(st.q) ? <ErroCarregar q={st.q} oque="a fatura" /> : <Spinner />
        ) : (
          <div className="finx-cel-form">
            <ErroApoio consultas={[[st.contas, OQUE.contas]]} />
            <div className="finx-cel-valor" data-testid="total-fatura">
              {brl(f.total)}
            </div>
            <p className="finx-cel-mudo">
              Fecha em {dataBRd(f.fechamento)} · vence em {dataBRd(f.vencimento)} · <span className={`status sit-${s!.cor}`}>{s!.rotulo}</span>
              {f.paga_em && <> em {dataBRd(f.paga_em)}</>}
            </p>

            {st.pagando && (
              <div className="finx-transf-previa">
                <h3>Pagar fatura</h3>
                {st.erros._ && <div className="note warn">{st.erros._}</div>}
                <Field label="Pagar com a conta" error={st.erros.conta_bancaria_id}>
                  <Select
                    value={st.pg.conta || st.sugerida}
                    onChange={(e) => st.setPg((x) => ({ ...x, conta: e.target.value }))}
                    placeholder="A da fatura"
                    options={(st.contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
                    data-testid="pagar-conta"
                  />
                </Field>
                <Field label="Data do pagamento" error={st.erros.data}>
                  <Input type="date" value={st.pg.data} onChange={(e) => st.setPg((x) => ({ ...x, data: e.target.value }))} data-testid="pagar-data" />
                </Field>
                <div className="finx-cel-acoes-col">
                  <Button
                    type="button"
                    className="cel-bt primary alto finx-cel-rodape-cheio"
                    onClick={st.executarPagar}
                    disabled={st.pagandoAgora}
                    carregando={st.pagandoAgora}
                    data-testid="confirmar-pagamento"
                  >
                    Confirmar pagamento de {brl(f.total)}
                  </Button>
                  <Button type="button" className="cel-bt ghost finx-cel-rodape-cheio" onClick={() => st.setPagando(false)}>
                    Cancelar
                  </Button>
                </div>
              </div>
            )}

            {st.itensDaFatura.length === 0 ? (
              <Empty icon={<CreditCard className="ic" />} title="Nenhuma compra nesta fatura" />
            ) : (
              <div data-testid="itens-fatura">
                {st.itensDaFatura.map((it) => (
                  <div className="finx-fatura-item" key={it.id} data-testid="item-fatura">
                    <div className="finx-fatura-item-topo">
                      <strong>
                        {it.descricao}{" "}
                        {it.natureza === "estorno" && <span className="status sit-verde">Estorno</span>}
                        {it.natureza === "credito" && <span className="status sit-verde">Crédito</span>}
                      </strong>
                      <span className="num">{it.natureza === "compra" ? brl(it.valor) : `-${brl(it.valor)}`}</span>
                    </div>
                    <p className="finx-cel-mudo">
                      {dataBRd(it.data)} · {it.parcelas > 1 ? `${it.parcela}/${it.parcelas}` : "À vista"}
                      {it.plano_conta ? ` · ${it.plano_conta}` : ""}
                    </p>
                    <div className="finx-cel-acoes-linha">
                      {st.can("financeiro.pagar.criar") && it.natureza === "compra" && Number(it.restante) > 0 && (
                        <Button type="button" className="cel-bt ghost" onClick={() => st.setEstornar(it)} data-testid="estornar-item">
                          Estornar
                        </Button>
                      )}
                      {st.can("financeiro.pagar.editar") && it.natureza !== "credito" && (
                        <button type="button" className="icon-btn" onClick={() => st.setEditar(it)} aria-label={`Editar ${it.descricao}`} data-testid="editar-item">
                          <PencilSimple className="ic" />
                        </button>
                      )}
                      {st.can("financeiro.pagar.editar") && f.status === "aberta" && it.natureza !== "credito" && (
                        <button type="button" className="icon-btn" disabled={st.excluindo} onClick={() => void st.excluir(it)} aria-label={`Excluir ${it.descricao}`}>
                          <Trash className="ic" />
                        </button>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>
        )}
      </Folha>
      {st.estornar && (
        <EstornoFolha
          item={st.estornar}
          onClose={() => st.setEstornar(null)}
          onSaved={() => {
            st.setEstornar(null);
            st.depois();
          }}
        />
      )}
      {st.editar && (
        <ItemFolha
          item={st.editar}
          onClose={() => st.setEditar(null)}
          onSaved={() => {
            st.setEditar(null);
            st.depois();
          }}
        />
      )}
      {st.confirmNode}
    </>
  );
}

function EstornoFolha({ item, onClose, onSaved }: { item: FaturaItem; onClose: () => void; onSaved: () => void }) {
  const form = useEstornoItemForm(item, onSaved, onClose);
  const guarda = useFecharComPergunta(form.sujo, form.fechar);
  return (
    <>
      <Folha
        aberta
        titulo={`Estornar ${item.descricao}`}
        onFechar={guarda.pedir}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={form.executar} disabled={form.ocupado} carregando={form.ocupado} data-testid="confirmar-estorno">
              Estornar
            </Button>
          </div>
        }
      >
        <span ref={guarda.ref} hidden />
        <div className="finx-cel-form">
          {form.erros._ && <div className="note warn">{form.erros._}</div>}
          <p className="finx-cel-mudo">
            Resta estornar {brl(item.restante)}. Compra parcelada: o estorno total cancela as parcelas futuras ainda abertas; o parcial é distribuído entre as restantes.
          </p>
          <Field label="Valor do estorno (R$)" req error={form.erros.valor}>
            <Input inputMode="decimal" value={form.f.valor} onChange={(e) => form.setF((x) => ({ ...x, valor: e.target.value }))} data-testid="estorno-valor" />
          </Field>
          <Field label="Data do estorno" error={form.erros.data} hint="Define a fatura que recebe o crédito">
            <Input type="date" value={form.f.data} onChange={(e) => form.setF((x) => ({ ...x, data: e.target.value }))} />
          </Field>
        </div>
      </Folha>
      {guarda.node}
    </>
  );
}

function ItemFolha({ item, onClose, onSaved }: { item: FaturaItem; onClose: () => void; onSaved: () => void }) {
  const form = useEditarItemForm(item, onSaved, onClose);
  const guarda = useFecharComPergunta(form.sujo, form.fechar);
  return (
    <>
      <Folha
        aberta
        titulo={`Editar ${item.descricao}`}
        onFechar={guarda.pedir}
        rodape={
          <div className="finx-cel-rodape-par">
            <Button type="button" className="cel-bt alto" onClick={guarda.pedir}>
              Cancelar
            </Button>
            <Button type="button" className="cel-bt primary alto" onClick={form.executar} disabled={form.ocupado} carregando={form.ocupado} data-testid="salvar-item">
              Salvar
            </Button>
          </div>
        }
      >
        <span ref={guarda.ref} hidden />
        <div className="finx-cel-form">
          <ErroApoio
            consultas={[
              [form.plano, OQUE.plano],
              [form.centros, OQUE.centros],
            ]}
          />
          {form.erros._ && <div className="note warn">{form.erros._}</div>}
          {item.parcelas > 1 && <p className="finx-cel-mudo">A alteração aplica-se a todas as parcelas da compra. Com o financeiro fechado no mês, não é possível.</p>}
          <Field label="Descrição" req error={form.erros.descricao}>
            <Input value={form.f.descricao} onChange={(e) => form.setF((x) => ({ ...x, descricao: e.target.value }))} />
          </Field>
          <Field label="Plano de contas" req error={form.erros.plano_conta_id}>
            <SelectBusca
              value={form.f.plano}
              onChange={(e) => form.setF((x) => ({ ...x, plano: e.target.value }))}
              options={contasDoPlano(form.plano.data, "pagar").map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))}
            />
          </Field>
          <Field label="Centro de custo" error={form.erros.centro_custo_id}>
            <Select
              value={form.f.centro}
              onChange={(e) => form.setF((x) => ({ ...x, centro: e.target.value }))}
              placeholder="Nenhum"
              options={(form.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
            />
          </Field>
        </div>
      </Folha>
      {guarda.node}
    </>
  );
}
