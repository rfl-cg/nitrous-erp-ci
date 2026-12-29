import { ArrowDown, ArrowLeft, ArrowUp, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { Empty, Field, Input, Modal, Select, Switch } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio } from "../../ui/ErroCarregar";
import { FinTabs, OQUE, useFinContas, useFinFormas, useFinPlano } from "./comum";
import { useCentros } from "../../lib/listas-apoio";
import { SelectBusca } from "../../ui/SelectBusca";
import {
  resumoRegra,
  useConciliacaoRegrasAcoes,
  useRegraForm,
  useRegrasConcQuery,
  type EstadoRegra,
  type RegraConc,
} from "./conciliacao-regras";

const ConciliacaoRegrasCelular = lazy(() => import("./celular/ConciliacaoRegrasCelular"));

export type Regra = RegraConc;
export { resumoRegra };

/** Cadastro de uma regra salva. `inicial` preenche o formulário (edição, ou nova regra criada a partir de uma linha do extrato). */
export function RegraModal({ regra, inicial, nota, onClose, onSaved }: { regra?: Regra; inicial?: Partial<EstadoRegra>; nota?: string; onClose: () => void; onSaved: () => void }) {
  const contas = useFinContas();
  const plano = useFinPlano();
  const formas = useFinFormas();
  const centros = useCentros();
  const r = useRegraForm({ regra, inicial, planoDados: plano.data, formasDados: formas.data, onSaved });
  const fechar = () => {
    r.limpar();
    onClose();
  };

  return (
    <Modal
      open
      onClose={fechar}
      title={regra ? "Editar regra de conciliação" : "Nova regra de conciliação"}
      wide
      footer={
        <>
          <button className="btn ghost" onClick={fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={() => void r.salvar()} disabled={r.salvando || !r.f.nome.trim()} data-testid="regra-salvar">
            Salvar regra
          </button>
        </>
      }
    >
      {nota && <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>{nota}</p>}
      {r.erros._ && <div className="conc-aviso warn">{r.erros._}</div>}
      <ErroApoio consultas={[[contas, OQUE.contas], [plano, OQUE.plano], [formas, OQUE.formas], [centros, OQUE.centros]]} />
      <div className="fgrid g2" data-testid="regra-form">
        <Field label="Nome" req span={2} error={r.erros.nome}>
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
        <h4 style={{ gridColumn: "1 / -1", margin: "6px 0 0", fontSize: 13 }}>Condições da regra</h4>
        <Field label="A descrição do banco contém" span={2} error={r.erros.texto} hint="Sem diferenciar maiúsculas e acentos.">
          <Input value={r.f.texto} onChange={(e) => r.set("texto", e.target.value)} maxLength={100} placeholder="Ex.: TARIFA" data-testid="regra-texto" />
        </Field>
        <Field label="Valor a partir de (R$)" error={r.erros.valor_min}>
          <Input inputMode="decimal" value={r.f.min} onChange={(e) => r.set("min", e.target.value)} placeholder="0,00" data-testid="regra-min" />
        </Field>
        <Field label="Valor até (R$)" error={r.erros.valor_max}>
          <Input inputMode="decimal" value={r.f.max} onChange={(e) => r.set("max", e.target.value)} placeholder="100,00" data-testid="regra-max" />
        </Field>
        <h4 style={{ gridColumn: "1 / -1", margin: "6px 0 0", fontSize: 13 }}>Então</h4>
        <Field label="Ação" span={2} error={r.erros.acao}>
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
          <Field label="Tolerância (R$)" span={2} error={r.erros.tolerancia} hint="Diferença aceita entre o valor do banco e o saldo do lançamento. A diferença é registrada como desconto ou juros na baixa.">
            <Input inputMode="decimal" value={r.f.tol} onChange={(e) => r.set("tol", e.target.value)} placeholder="0,05" data-testid="regra-tolerancia" />
          </Field>
        )}
        <div className="fin-bool" style={{ gridColumn: "1 / -1", display: "grid", gap: 10 }}>
          <label style={{ display: "flex", gap: 10, alignItems: "center", minHeight: 44 }}>
            <Switch checked={r.f.auto} onChange={(v) => r.set("auto", v)} label="Aplicar automaticamente nas próximas importações" />
            <span>
              Aplicar automaticamente nas próximas importações
              <small style={{ display: "block", color: "var(--text-3)" }}>
                {r.f.auto ? "A linha é importada já conciliada (é possível desfazer o lote). A baixa de lançamento em aberto só se aplica com um único candidato." : "Desativado: apenas sugere, e você aceita."}
              </small>
            </span>
          </label>
          {regra && (
            <label style={{ display: "flex", gap: 10, alignItems: "center", minHeight: 44 }}>
              <Switch checked={r.f.ativa} onChange={(v) => r.set("ativa", v)} label="Regra ativa" />
              <span>Regra ativa</span>
            </label>
          )}
        </div>
      </div>
    </Modal>
  );
}

export function ConciliacaoRegras() {
  return <VistaPorModo celular={<ConciliacaoRegrasCelular />} mesa={<ConciliacaoRegrasMesa />} />;
}

function ConciliacaoRegrasMesa() {
  const lista = useRegrasConcQuery();
  const regras = lista.data ?? [];
  const s = useConciliacaoRegrasAcoes(regras);

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">
            <Link to="/financeiro/conciliacao" className="back">
              <ArrowLeft className="ic" /> Conciliação bancária
            </Link>
          </div>
          <h1>Regras de conciliação</h1>
          <p className="sub">Aplicadas na ordem da lista: prevalece a primeira que corresponder à linha do extrato. As regras da conta (CPF/CNPJ, exata, aproximada e descrição) continuam aplicadas às demais.</p>
        </div>
        {s.pode && (
          <div className="actions">
            <button className="btn primary" onClick={() => s.setEdit("nova")} data-testid="regra-nova">
              <Plus className="ic" />
              Nova regra
            </button>
          </div>
        )}
      </div>
      <FinTabs />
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
                  <button className="btn primary" onClick={() => s.setEdit("nova")}>
                    Nova regra
                  </button>
                ) : undefined
              }
            />
          ) : null
        }
      >
        <div className="regras reveal" data-testid="regras-lista">
          {regras.map((r, i) => (
            <div key={r.id} className={`regra ${r.ativa ? "" : "pausada"}`} data-testid="regra">
              <span className="regra-n">{i + 1}</span>
              <div className="regra-t">
                <b>{r.nome}</b>
                <small>{resumoRegra(r)}</small>
                <span className="regra-tags">
                  <span className={`status ${r.ativa ? "sit-verde" : "sit-cinza"}`}>{r.ativa ? "Ativa" : "Pausada"}</span>
                  {r.automatica && <span className="status sit-azul">Aplicação automática</span>}
                  <small>{r.usos === 0 ? "ainda não usada" : `usada ${r.usos} ${r.usos === 1 ? "vez" : "vezes"}`}</small>
                </span>
              </div>
              {s.pode && (
                <div className="regra-a">
                  <button className="btn ghost icon-btn" aria-label="Subir na ordem" disabled={i === 0 || s.ocupado} onClick={() => void s.mover(i, -1)} data-testid="regra-subir">
                    <ArrowUp className="ic" />
                  </button>
                  <button className="btn ghost icon-btn" aria-label="Descer na ordem" disabled={i === regras.length - 1 || s.ocupado} onClick={() => void s.mover(i, 1)} data-testid="regra-descer">
                    <ArrowDown className="ic" />
                  </button>
                  <Switch checked={r.ativa} onChange={() => void s.alternar(r)} label={r.ativa ? `Pausar ${r.nome}` : `Ativar ${r.nome}`} />
                  <button className="btn ghost icon-btn" aria-label={`Editar ${r.nome}`} disabled={s.ocupado} onClick={() => s.setEdit(r)} data-testid="regra-editar">
                    <PencilSimple className="ic" />
                  </button>
                  <button className="btn ghost icon-btn" aria-label={`Excluir ${r.nome}`} disabled={s.ocupado} onClick={() => void s.excluir(r)} data-testid="regra-excluir">
                    <Trash className="ic" />
                  </button>
                </div>
              )}
            </div>
          ))}
        </div>
      </CorpoDaLista>
      {s.edit && (
        <RegraModal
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
    </>
  );
}
