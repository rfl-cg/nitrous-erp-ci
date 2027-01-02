// Adiantamentos a fornecedores no celular (CEL-13B): saldo total disponível, cartão de pagamento antecipado
// (idempotente + código do gerente + ação única) e lista de adiantamentos com estorno protegido em folha de detalhe.
import { HandCoins } from "@phosphor-icons/react";
import { useState } from "react";
import { brl } from "../../../lib/format";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { ListaCelular } from "../../../ui/celular/ListaCelular";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { Button, Empty, Field, Input, Select } from "../../../ui/ui";
import { dataBRd, EntidadeEscolhida, OQUE } from "../comum";
import { SITUACAO_ADIANTAMENTO, useAdiantamentos, type Adiantamento } from "../adiantamentos-regras";
import "./fin-extras-celular.css";

export default function AdiantamentosCelular() {
  const st = useAdiantamentos(true);
  const [detalhe, setDetalhe] = useState<Adiantamento | null>(null);
  const semRede = !st.lista.data && st.lista.isPaused && !st.lista.isError;
  const detalheAtual = detalhe ? st.itens.find((x) => x.id === detalhe.id) ?? detalhe : null;

  return (
    <div className="finx-cel">
      <Tela nome="fin-adiantamentos" topo={<Topo titulo="Adiantamentos a fornecedores" />}>
        {!st.lista.isError && st.lista.data && (
          <p className="cel-total" data-testid="adiantamento-saldo-total">
            <span>Crédito disponível</span>
            <strong>{brl(st.lista.data.saldo_total)}</strong>
          </p>
        )}

        {st.podeAdiantar && (
          <section className="cel-cartao finx-cel-cartao">
            <h2>Pagar adiantado</h2>
            <p className="finx-cel-mudo">O valor sai da conta uma vez e vira crédito do fornecedor para abater contas a pagar.</p>
            {st.erros._ && <div className="note warn">{st.erros._}</div>}
            <ErroApoio
              consultas={[
                [st.contas, OQUE.contas],
                [st.formas, OQUE.formas],
              ]}
            />
            <div className="finx-cel-form">
              <Field como="grupo" label="Fornecedor" req error={st.erros.fornecedor_id}>
                <div className="finx-cel-entidade">
                  <EntidadeEscolhida
                    tipo="fornecedor"
                    escolhida={st.forn}
                    onPick={st.setForn}
                    onLimpar={() => st.setForn(null)}
                    rotulo="Alterar fornecedor"
                    espalhado
                  />
                </div>
              </Field>
              <div className="finx-cel-par">
                <Field label="Valor (R$)" req error={st.erros.valor}>
                  <Input inputMode="decimal" value={st.f.valor} onChange={(e) => st.set("valor", e.target.value)} placeholder="0,00" data-testid="adiantamento-valor" />
                </Field>
                <Field label="Data do pagamento" req error={st.erros.data}>
                  <Input type="date" value={st.f.data} onChange={(e) => st.set("data", e.target.value)} />
                </Field>
              </div>
              <Field label="Conta bancária" req error={st.erros.conta_bancaria_id}>
                <Select
                  value={st.f.conta || st.contasLoja[0]?.id || ""}
                  onChange={(e) => st.set("conta", e.target.value)}
                  options={st.contasLoja.map((c) => ({ value: c.id, label: c.nome }))}
                  data-testid="adiantamento-conta"
                />
              </Field>
              <Field label="Forma de pagamento" req error={st.erros.forma_pagamento_id}>
                <Select value={st.f.forma || st.formasOk[0]?.id || ""} onChange={(e) => st.set("forma", e.target.value)} options={st.formasOk.map((x) => ({ value: x.id, label: x.nome }))} />
              </Field>
              <Field label="Observações">
                <Input value={st.f.obs} onChange={(e) => st.set("obs", e.target.value)} />
              </Field>
              <Button
                type="button"
                className="cel-bt primary alto finx-cel-rodape-cheio"
                onClick={st.salvar}
                disabled={st.salvando}
                carregando={st.salvando}
                aria-busy={st.salvando}
                data-testid="adiantamento-salvar"
              >
                Pagar adiantado
              </Button>
            </div>
          </section>
        )}

        <Secao titulo="Adiantamentos pagos">
          {semRede ? (
            <div className="cel-cartao finx-cel-cartao">
              <SemConexao detalhe="Conecte-se à internet para consultar os adiantamentos pagos." />
              <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
                Tentar novamente
              </Button>
            </div>
          ) : (
            <ListaCelular
              consulta={st.lista}
              oque="os adiantamentos"
              rotulo="Adiantamentos pagos"
              itens={st.itens}
              chave={(a) => a.id}
              paginacao={st.lista}
              vazio={<Empty icon={<HandCoins className="ic" />} title="Nenhum adiantamento ainda" />}
              linha={(a) => {
                const sit = SITUACAO_ADIANTAMENTO[a.situacao] ?? { rotulo: a.situacao, tom: "neutro" as const };
                return (
                  <Linha
                    titulo={a.fornecedor_nome}
                    secundaria={`${dataBRd(a.data)} · ${a.conta_nome} · saldo ${brl(a.saldo)}`}
                    valor={brl(a.valor)}
                    situacao={{ texto: sit.rotulo, tom: sit.tom }}
                    seta
                    abreDialogo
                    aoTocar={() => setDetalhe(a)}
                    testid="linha-adiantamento"
                  />
                );
              }}
            />
          )}
        </Secao>
      </Tela>

      {detalheAtual && (
        <Folha
          aberta
          titulo={detalheAtual.fornecedor_nome}
          onFechar={() => setDetalhe(null)}
          rodape={
            st.podeAdiantar && detalheAtual.situacao === "ativo" && detalheAtual.saldo === detalheAtual.valor ? (
              <Button
                type="button"
                className="cel-bt danger alto finx-cel-rodape-cheio"
                disabled={st.estornando}
                carregando={st.estornando}
                aria-label={`Estornar adiantamento de ${detalheAtual.fornecedor_nome}`}
                onClick={() => void st.estornar(detalheAtual, () => setDetalhe(null))}
              >
                Estornar adiantamento
              </Button>
            ) : undefined
          }
        >
          <div className="finx-cel-form">
            <div className="finx-cel-valor">{brl(detalheAtual.valor)}</div>
            <dl className="finx-cel-dl">
              <div>
                <dt>Situação</dt>
                <dd>{SITUACAO_ADIANTAMENTO[detalheAtual.situacao]?.rotulo ?? detalheAtual.situacao}</dd>
              </div>
              <div>
                <dt>Saldo disponível</dt>
                <dd>{brl(detalheAtual.saldo)}</dd>
              </div>
              <div>
                <dt>Data</dt>
                <dd>{dataBRd(detalheAtual.data)}</dd>
              </div>
              <div>
                <dt>Conta</dt>
                <dd>{detalheAtual.conta_nome}</dd>
              </div>
            </dl>
          </div>
        </Folha>
      )}

      {st.confirmNode}
      {st.gerenteNode}
    </div>
  );
}
