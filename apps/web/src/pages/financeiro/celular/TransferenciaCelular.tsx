// Transferência entre contas no celular (CEL-13B): mostra De, Para, Valor e os saldos resultantes antes de confirmar,
// com confirmação protegida, `Idempotency-Key`, seção recolhível compartilhada (`ui/celular/Recolhivel`) e histórico.
import type { Schemas } from "@nitrous/api-client";
import { ArrowsLeftRight, Trash } from "@phosphor-icons/react";
import { useState } from "react";
import { useEstadoDaTela } from "../../../lib/estado-da-tela";
import { brl } from "../../../lib/format";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha } from "../../../ui/celular/Folha";
import { Linha } from "../../../ui/celular/Linha";
import { ListaCelular } from "../../../ui/celular/ListaCelular";
import { Recolhivel } from "../../../ui/celular/Recolhivel";
import { Secao } from "../../../ui/celular/Secao";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, Input, Select } from "../../../ui/ui";
import { dataBRd, EntidadeEscolhida, OQUE, type EntidadeTipo } from "../comum";
import {
  CAMPOS_TRANSF_EXTRAS,
  TIPOS_TRANSF,
  useTransferencia,
  type EntidadeTransf,
} from "../transferencia-regras";
import "./fin-extras-celular.css";

function CamposEntidadeCel({ lado, valor, onChange, erro }: { lado: "origem" | "destino"; valor: EntidadeTransf; onChange: (v: EntidadeTransf) => void; erro?: string }) {
  const rotulo = TIPOS_TRANSF.find((t) => t.value === valor.tipo)?.label ?? "";
  return (
    <>
      <Field label={`Tipo de entidade (${lado})`}>
        <Select
          value={valor.tipo}
          onChange={(e) => onChange({ tipo: e.target.value as EntidadeTipo, sel: null })}
          options={TIPOS_TRANSF}
          data-testid={`transf-tipo-${lado}`}
        />
      </Field>
      <Field como="grupo" label={rotulo} hint="Contraparte da movimentação. Opcional" error={erro}>
        <div className="finx-cel-entidade" data-testid={`transf-entidade-${lado}`}>
          <EntidadeEscolhida
            tipo={valor.tipo}
            escolhida={valor.sel}
            onPick={(sel) => onChange({ ...valor, sel })}
            onLimpar={() => onChange({ ...valor, sel: null })}
            rotulo={`Alterar a entidade ${lado === "origem" ? "da origem" : "do destino"}`}
            espalhado
          />
        </div>
      </Field>
    </>
  );
}

export default function TransferenciaCelular() {
  const [extrasAberto, setExtrasAberto] = useEstadoDaTela("fin-transf:extras", false);
  const st = useTransferencia({
    protegido: true,
    confirmarAntes: true,
    aoErro: (erros) => {
      if (Object.keys(erros).some((k) => CAMPOS_TRANSF_EXTRAS.has(k))) {
        setExtrasAberto(true);
      }
    },
  });
  const [detalhe, setDetalhe] = useState<Schemas["TransferenciaContas"] | null>(null);
  const semRede = !st.lista.data && st.lista.isPaused && !st.lista.isError;
  const itens = st.lista.data?.items ?? [];
  const detalheAtual = detalhe ? itens.find((x) => x.id === detalhe.id) ?? detalhe : null;
  const mostrarPrevia = !!(st.resumo.origem || st.resumo.destino || st.resumo.valor > 0);

  return (
    <div className="finx-cel">
      <Tela nome="fin-transferencia" topo={<Topo titulo="Transferência entre contas" />}>
        {st.podeTransferir && (
          <section className="cel-cartao finx-cel-cartao">
            <h2>Nova transferência</h2>
            <p className="finx-cel-mudo">O valor sai da conta de origem e entra na conta de destino em um único passo, com dois lançamentos quitados.</p>
            {st.erros._ && <div className="note warn">{st.erros._}</div>}
            <ErroApoio
              consultas={[
                [st.contas, OQUE.contas],
                [st.plano, OQUE.plano],
                [st.centros, OQUE.centros],
                [st.formas, OQUE.formas],
              ]}
            />
            <div className="finx-cel-form">
              <Field label="Conta de origem" req error={st.erros.conta_origem_id}>
                <Select
                  value={st.f.origem}
                  onChange={(e) => st.set("origem", e.target.value)}
                  placeholder="Selecione"
                  options={st.contasLoja.map((c) => ({ value: c.id, label: c.nome }))}
                  data-testid="transf-origem"
                />
              </Field>
              <Field label="Conta de destino" req error={st.erros.conta_destino_id}>
                <Select
                  value={st.f.destino}
                  onChange={(e) => st.set("destino", e.target.value)}
                  placeholder="Selecione"
                  options={st.contasLoja.map((c) => ({ value: c.id, label: c.nome }))}
                  data-testid="transf-destino"
                />
              </Field>
              <div className="finx-cel-par">
                <Field label="Valor (R$)" req error={st.erros.valor}>
                  <Input inputMode="decimal" value={st.f.valor} onChange={(e) => st.set("valor", e.target.value)} placeholder="0,00" data-testid="transf-valor" />
                </Field>
                <Field label="Vencimento" req error={st.erros.vencimento} hint="Data da transferência">
                  <Input type="date" value={st.f.venc} onChange={(e) => st.set("venc", e.target.value)} />
                </Field>
              </div>
              <Field label="Forma de pagamento" req error={st.erros.forma_pagamento_id} hint="Apenas formas de pagamento e recebimento">
                <Select
                  value={st.f.forma || st.formasOk[0]?.id || ""}
                  onChange={(e) => st.set("forma", e.target.value)}
                  options={st.formasOk.map((x) => ({ value: x.id, label: x.nome }))}
                />
              </Field>
              <Field label="Descrição" req error={st.erros.descricao}>
                <Input value={st.f.desc} onChange={(e) => st.set("desc", e.target.value)} />
              </Field>

              <Recolhivel
                titulo="Classificação e contraparte"
                classe="finx-recolhivel"
                aberta={extrasAberto}
                aoAlternar={setExtrasAberto}
                sempreMontada
              >
                <Field label="Plano de contas (origem)" hint="Padrão: 1.5.2 Ajuste de caixa" error={st.erros.plano_conta_id}>
                  <SelectBusca
                    value={st.f.planoO}
                    onChange={(e) => st.set("planoO", e.target.value)}
                    placeholder="1.5.2 - Ajuste de caixa"
                    options={st.planosPag.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))}
                  />
                </Field>
                <Field label="Centro de custo (origem)">
                  <Select
                    value={st.f.centroO}
                    onChange={(e) => st.set("centroO", e.target.value)}
                    placeholder="Nenhum"
                    options={(st.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
                  />
                </Field>
                <CamposEntidadeCel lado="origem" valor={st.entO} onChange={st.setEntO} erro={st.erros.pessoa_id} />

                <Field label="Plano de contas (destino)" hint="Padrão: 2.3.1 Ajuste de caixa" error={st.erros.destino_plano_conta_id}>
                  <SelectBusca
                    value={st.f.planoD}
                    onChange={(e) => st.set("planoD", e.target.value)}
                    placeholder="2.3.1 - Ajuste de caixa"
                    options={st.planosRec.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))}
                  />
                </Field>
                <Field label="Centro de custo (destino)">
                  <Select
                    value={st.f.centroD}
                    onChange={(e) => st.set("centroD", e.target.value)}
                    placeholder="Nenhum"
                    options={(st.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
                  />
                </Field>
                <CamposEntidadeCel lado="destino" valor={st.entD} onChange={st.setEntD} erro={st.erros.destino_pessoa_id} />

                <Field label="Data de competência" req error={st.erros.competencia}>
                  <Input type="date" value={st.f.comp} onChange={(e) => st.set("comp", e.target.value)} />
                </Field>
                <Field label="Observações">
                  <Input value={st.f.obs} onChange={(e) => st.set("obs", e.target.value)} />
                </Field>
              </Recolhivel>

              {mostrarPrevia && (
                <div className="finx-transf-previa" data-testid="transf-previa">
                  <h3>Resumo antes de confirmar</h3>
                  <dl className="finx-cel-dl">
                    {st.resumo.origem && (
                      <div>
                        <dt>De ({st.resumo.origem.nome})</dt>
                        <dd>
                          {brl(st.resumo.origem.atual)} → <b className={st.resumo.origem.depois < 0 ? "finx-cel-neg" : ""}>{brl(st.resumo.origem.depois)}</b>
                        </dd>
                      </div>
                    )}
                    {st.resumo.destino && (
                      <div>
                        <dt>Para ({st.resumo.destino.nome})</dt>
                        <dd>
                          {brl(st.resumo.destino.atual)} → <b>{brl(st.resumo.destino.depois)}</b>
                        </dd>
                      </div>
                    )}
                    {st.resumo.valor > 0 && (
                      <div className="finx-cel-dl-destaque">
                        <dt>Valor</dt>
                        <dd>{brl(st.resumo.valor)}</dd>
                      </div>
                    )}
                  </dl>
                </div>
              )}

              <Button
                type="button"
                className="cel-bt primary alto finx-cel-rodape-cheio"
                onClick={st.salvar}
                disabled={st.salvando}
                carregando={st.salvando}
                aria-busy={st.salvando}
                data-testid="transferir"
              >
                Transferir
              </Button>
            </div>
          </section>
        )}

        <Secao titulo="Transferências realizadas">
          {semRede ? (
            <div className="cel-cartao finx-cel-cartao">
              <SemConexao detalhe="Conecte-se à internet para consultar as transferências realizadas." />
              <Button type="button" className="cel-bt" onClick={() => void st.lista.refetch()}>
                Tentar novamente
              </Button>
            </div>
          ) : (
            <ListaCelular
              consulta={st.lista}
              oque="as transferências"
              rotulo="Transferências realizadas"
              itens={itens}
              chave={(t) => t.id}
              vazio={<Empty icon={<ArrowsLeftRight className="ic" />} title="Nenhuma transferência ainda" />}
              linha={(t) => (
                <Linha
                  titulo={t.descricao}
                  secundaria={`${t.conta_origem} → ${t.conta_destino} · ${dataBRd(t.data)}`}
                  valor={brl(t.valor)}
                  seta
                  abreDialogo
                  aoTocar={() => setDetalhe(t)}
                  testid="linha-transferencia"
                />
              )}
            />
          )}
        </Secao>
      </Tela>

      {detalheAtual && (
        <Folha
          aberta
          titulo={detalheAtual.descricao}
          onFechar={() => setDetalhe(null)}
          rodape={
            st.podeDesfazer ? (
              <Button
                type="button"
                className="cel-bt danger alto finx-cel-rodape-cheio"
                disabled={st.desfazendo}
                carregando={st.desfazendo}
                aria-label={`Desfazer transferência de ${detalheAtual.descricao}`}
                onClick={() => void st.desfazer(detalheAtual.id, () => setDetalhe(null))}
              >
                <Trash className="ic" aria-hidden="true" />
                Desfazer transferência
              </Button>
            ) : undefined
          }
        >
          <div className="finx-cel-form">
            <div className="finx-cel-valor">{brl(detalheAtual.valor)}</div>
            <dl className="finx-cel-dl">
              <div>
                <dt>Data</dt>
                <dd>{dataBRd(detalheAtual.data)}</dd>
              </div>
              <div>
                <dt>De</dt>
                <dd>{detalheAtual.conta_origem}</dd>
              </div>
              <div>
                <dt>Para</dt>
                <dd>{detalheAtual.conta_destino}</dd>
              </div>
            </dl>
          </div>
        </Folha>
      )}
      {st.confirmNode}
    </div>
  );
}
