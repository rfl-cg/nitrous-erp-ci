// Regras de conciliação bancária no celular (CEL-14A).
// Reaproveita os ganchos de `../conciliacao-regras.ts` e `Folha` para criar/editar regras.
import { ArrowDown, ArrowUp, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useNavigate } from "@tanstack/react-router";
import { useId } from "react";
import { useCentros } from "../../../lib/listas-apoio";
import { ehErroDeRede } from "../../../lib/offline/rede";
import { SemConexao } from "../../../ui/celular/Estados";
import { Folha } from "../../../ui/celular/Folha";
import { Tela } from "../../../ui/celular/Tela";
import { Topo } from "../../../ui/celular/Topo";
import { useFecharComPergunta } from "../../../ui/celular/useFecharComPergunta";
import { CorpoDaLista } from "../../../ui/CorpoDaLista";
import { ErroApoio } from "../../../ui/ErroCarregar";
import { SelectBusca } from "../../../ui/SelectBusca";
import { Button, Empty, Field, Input, Select, Switch } from "../../../ui/ui";
import { OQUE, useFinContas, useFinFormas, useFinPlano } from "../comum";
import { resumoRegra, useConciliacaoRegrasAcoes, useRegraForm, useRegrasConcQuery, type EstadoRegra, type RegraConc } from "../conciliacao-regras";
import "./conciliacao-celular.css";

export function RegraFolha({
  regra,
  inicial,
  nota,
  onClose,
  onSaved,
}: {
  regra?: RegraConc;
  inicial?: Partial<EstadoRegra>;
  nota?: string;
  onClose: () => void;
  onSaved: () => void;
}) {
  const contas = useFinContas();
  const plano = useFinPlano();
  const formas = useFinFormas();
  const centros = useCentros();
  const r = useRegraForm({ regra, inicial, planoDados: plano.data, formasDados: formas.data, onSaved });
  const motivoId = useId();

  const fecharDeVerdade = () => {
    r.limpar();
    onClose();
  };
  const fechar = useFecharComPergunta(r.sujo, fecharDeVerdade);
  const desabilitado = r.salvando || !r.f.nome.trim();

  return (
    <>
      <Folha
        aberta
        titulo={regra ? "Editar regra de conciliação" : "Nova regra de conciliação"}
        onFechar={r.sujo ? fechar.pedir : fecharDeVerdade}
        rodape={
          <div className="c14-rodape-folha">
            <div className="c14-rodape-bts">
              <button type="button" className="btn ghost cel-bt" onClick={r.sujo ? fechar.pedir : fecharDeVerdade}>
                Cancelar
              </button>
              <Button
                type="button"
                className="primary cel-bt"
                carregando={r.salvando}
                disabled={desabilitado}
                aria-describedby={desabilitado && r.motivoDesabilitado ? motivoId : undefined}
                onClick={() => void r.salvar()}
                data-testid="regra-salvar"
              >
                Salvar regra
              </Button>
            </div>
            {desabilitado && r.motivoDesabilitado && (
              <p id={motivoId} className="c14-motivo" role="note">
                {r.motivoDesabilitado}
              </p>
            )}
          </div>
        }
      >
        <span ref={fechar.ref} hidden />
        <div className="c14-form" data-testid="regra-form">
          {nota && <p className="c14-nota">{nota}</p>}
          {r.erros._ && (
            <div className="c14-aviso warn" role="alert">
              {r.erros._}
            </div>
          )}
          <ErroApoio consultas={[[contas, OQUE.contas], [plano, OQUE.plano], [formas, OQUE.formas], [centros, OQUE.centros]]} />
          <Field label="Nome" req error={r.erros.nome}>
            <Input value={r.f.nome} onChange={(e) => r.set("nome", e.target.value)} maxLength={80} data-testid="regra-nome" />
          </Field>
          <Field label="Conta bancária" error={r.erros.conta_id}>
            <Select value={r.f.conta} onChange={(e) => r.set("conta", e.target.value)} placeholder="Todas as contas" options={(contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
          </Field>
          <Field label="Sentido da linha do banco" error={r.erros.sentido}>
            <Select
              value={r.f.sentido}
              onChange={(e) => r.set("sentido", e.target.value as EstadoRegra["sentido"])}
              options={[
                { value: "saida", label: "Saída (pagamento)" },
                { value: "entrada", label: "Entrada (recebimento)" },
                ...(r.f.acao === "baixar" ? [{ value: "ambos", label: "Entrada ou saída" }] : []),
              ]}
              data-testid="regra-sentido"
            />
          </Field>

          <p className="c14-rotulo" style={{ margin: "4px 0 0" }}>
            Condições da regra
          </p>
          <Field label="A descrição do banco contém" error={r.erros.texto} hint="Sem diferenciar maiúsculas e acentos.">
            <Input value={r.f.texto} onChange={(e) => r.set("texto", e.target.value)} maxLength={100} placeholder="Ex.: TARIFA" data-testid="regra-texto" />
          </Field>
          <div className="c14-par">
            <Field label="Valor a partir de (R$)" error={r.erros.valor_min}>
              <Input inputMode="decimal" value={r.f.min} onChange={(e) => r.set("min", e.target.value)} placeholder="0,00" data-testid="regra-min" />
            </Field>
            <Field label="Valor até (R$)" error={r.erros.valor_max}>
              <Input inputMode="decimal" value={r.f.max} onChange={(e) => r.set("max", e.target.value)} placeholder="100,00" data-testid="regra-max" />
            </Field>
          </div>

          <p className="c14-rotulo" style={{ margin: "4px 0 0" }}>
            Então
          </p>
          <Field label="Ação" error={r.erros.acao}>
            <Select
              value={r.f.acao}
              onChange={(e) => r.setAcao(e.target.value as EstadoRegra["acao"])}
              options={[
                { value: "criar", label: "Criar o lançamento e baixar" },
                { value: "baixar", label: "Baixar um lançamento em aberto de valor igual" },
              ]}
              data-testid="regra-acao"
            />
          </Field>
          {r.f.acao === "criar" ? (
            <>
              <Field label="Categoria (plano de contas)" req error={r.erros.plano_conta_id}>
                <SelectBusca value={r.planoOk} onChange={(e) => r.set("plano", e.target.value)} placeholder="Selecione" options={r.planos.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="regra-plano" />
              </Field>
              <Field label="Centro de custo" error={r.erros.centro_custo_id}>
                <Select value={r.f.centro} onChange={(e) => r.set("centro", e.target.value)} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
              </Field>
              <Field label="Forma de pagamento" req error={r.erros.forma_pagamento_id}>
                <Select value={r.forma} onChange={(e) => r.set("forma", e.target.value)} options={r.formasOk.map((x) => ({ value: x.id, label: x.nome }))} data-testid="regra-forma" />
              </Field>
              <Field label="Descrição do lançamento" error={r.erros.descricao_lancamento} hint="Vazio = o texto do banco.">
                <Input value={r.f.descLanc} onChange={(e) => r.set("descLanc", e.target.value)} maxLength={200} />
              </Field>
            </>
          ) : (
            <Field label="Tolerância (R$)" error={r.erros.tolerancia} hint="Diferença aceita entre o valor do banco e o saldo do lançamento. A diferença é registrada como desconto ou juros na baixa.">
              <Input inputMode="decimal" value={r.f.tol} onChange={(e) => r.set("tol", e.target.value)} placeholder="0,05" data-testid="regra-tolerancia" />
            </Field>
          )}

          <div className="c14-switch-linha">
            <div className="c14-switch-texto">
              <span className="c14-switch-rotulo">Aplicar automaticamente nas próximas importações</span>
              <small>{r.f.auto ? "A linha é importada já conciliada (é possível desfazer o lote)." : "Desativado: apenas sugere, e você aceita."}</small>
            </div>
            <Switch checked={r.f.auto} onChange={(v) => r.set("auto", v)} label="Aplicar automaticamente nas próximas importações" />
          </div>
          {regra && (
            <div className="c14-switch-linha">
              <div className="c14-switch-texto">
                <span className="c14-switch-rotulo">Regra ativa</span>
              </div>
              <Switch checked={r.f.ativa} onChange={(v) => r.set("ativa", v)} label="Regra ativa" />
            </div>
          )}
        </div>
      </Folha>
      {fechar.node}
    </>
  );
}

export default function ConciliacaoRegrasCelular() {
  const nav = useNavigate();
  const lista = useRegrasConcQuery();
  const regras = lista.data ?? [];
  const s = useConciliacaoRegrasAcoes(regras);
  const semRede = !lista.data && (lista.isPaused || (lista.isError && ehErroDeRede(lista.error)));

  return (
    <div className="c14-cel">
      <Tela
        nome="conciliacao-regras"
        topo={
          <Topo
            titulo="Regras de conciliação"
            aoVoltar={() => void nav({ to: "/financeiro/conciliacao" })}
            acoes={[s.pode ? { rotulo: "Nova regra", icone: Plus, aoTocar: () => s.setEdit("nova"), abre: "dialog" } : undefined]}
          />
        }
      >
        <p className="c14-nota">Aplicadas na ordem da lista: prevalece a primeira que corresponder à linha do extrato.</p>
        {s.pode && (
          <button type="button" className="btn primary cel-bt largo" onClick={() => s.setEdit("nova")} data-testid="regra-nova">
            <Plus className="ic" aria-hidden="true" />
            Nova regra
          </button>
        )}

        {semRede ? (
          <SemConexao detalhe="Reconecte para consultar as regras de conciliação." />
        ) : (
          <CorpoDaLista
            q={lista}
            oque="as regras"
            vazio={
              regras.length === 0 ? (
                <Empty
                  title="Nenhuma regra ainda"
                  text="Salve uma regra a partir de uma linha do extrato (“descrição contém TARIFA → despesa”) para que as próximas importações sejam resolvidas automaticamente."
                  action={
                    s.pode ? (
                      <button type="button" className="btn primary cel-bt" onClick={() => s.setEdit("nova")}>
                        Nova regra
                      </button>
                    ) : undefined
                  }
                />
              ) : null
            }
          >
            <div className="c14-regras" data-testid="regras-lista">
              {regras.map((r, i) => (
                <article key={r.id} className={`cel-cartao c14-regra ${r.ativa ? "" : "pausada"}`} data-testid="regra">
                  <div className="c14-regra-topo">
                    <span className="c14-regra-n" aria-hidden="true">
                      {i + 1}
                    </span>
                    <div className="c14-regra-texto">
                      <b>{r.nome}</b>
                      <small>{resumoRegra(r)}</small>
                      <div className="c14-regra-tags">
                        <span className="c14-selo" style={{ marginTop: 0 }} data-tom={r.ativa ? "sucesso" : "neutro"}>
                          {r.ativa ? "Ativa" : "Pausada"}
                        </span>
                        {r.automatica && (
                          <span className="c14-selo" style={{ marginTop: 0 }} data-tom="info">
                            Aplicação automática
                          </span>
                        )}
                        <small>{r.usos === 0 ? "ainda não usada" : `usada ${r.usos} ${r.usos === 1 ? "vez" : "vezes"}`}</small>
                      </div>
                    </div>
                  </div>
                  {s.pode && (
                    <div className="c14-regra-acoes">
                      <Switch checked={r.ativa} onChange={() => void s.alternar(r)} label={r.ativa ? `Pausar ${r.nome}` : `Ativar ${r.nome}`} />
                      <div className="c14-regra-bts">
                        <button
                          type="button"
                          className="btn ghost icon-btn"
                          aria-label="Subir na ordem"
                          title={i === 0 ? "Já está em primeiro lugar" : "Subir na ordem"}
                          disabled={i === 0 || s.ocupado}
                          onClick={() => void s.mover(i, -1)}
                          data-testid="regra-subir"
                        >
                          <ArrowUp className="ic" aria-hidden="true" />
                        </button>
                        <button
                          type="button"
                          className="btn ghost icon-btn"
                          aria-label="Descer na ordem"
                          title={i === regras.length - 1 ? "Já está em último lugar" : "Descer na ordem"}
                          disabled={i === regras.length - 1 || s.ocupado}
                          onClick={() => void s.mover(i, 1)}
                          data-testid="regra-descer"
                        >
                          <ArrowDown className="ic" aria-hidden="true" />
                        </button>
                        <button type="button" className="btn ghost icon-btn" aria-label={`Editar ${r.nome}`} disabled={s.ocupado} onClick={() => s.setEdit(r)} data-testid="regra-editar">
                          <PencilSimple className="ic" aria-hidden="true" />
                        </button>
                        <button type="button" className="btn ghost icon-btn" aria-label={`Excluir ${r.nome}`} disabled={s.ocupado} onClick={() => void s.excluir(r, true)} data-testid="regra-excluir">
                          <Trash className="ic" aria-hidden="true" />
                        </button>
                      </div>
                    </div>
                  )}
                </article>
              ))}
            </div>
          </CorpoDaLista>
        )}
      </Tela>
      {s.edit && (
        <RegraFolha
          regra={s.edit === "nova" ? undefined : s.edit}
          onClose={() => s.setEdit(null)}
          onSaved={() => {
            s.setEdit(null);
            s.toast("Regra salva");
            s.refresh();
          }}
        />
      )}
      {s.node}
    </div>
  );
}
