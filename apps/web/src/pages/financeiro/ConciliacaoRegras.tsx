import { msgErroSimples } from "../../lib/erro";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { ArrowDown, ArrowLeft, ArrowUp, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { brl } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { Empty, Field, Input, Modal, Select, Switch, useConfirm, useToast } from "../../ui/ui";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { ErroApoio } from "../../ui/ErroCarregar";
import { contasDoPlano, errosDe, FinTabs, OQUE, useFinContas, useFinFormas, useFinPlano } from "./comum";
import { useCentros } from "../../lib/listas-apoio";
import { parseNum } from "../../lib/numeros";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { SelectBusca } from "../../ui/SelectBusca";

export type Regra = Schemas["RegraConciliacao"];
type RegraIn = Schemas["RegraConciliacaoInput"];

const SENTIDO: Record<string, string> = { entrada: "entrada", saida: "saída", ambos: "entrada ou saída" };

/** Frase curta da regra: «Descrição contém TARIFA · saída · até R$ 100,00 → cria lançamento em Despesas bancárias». */
export function resumoRegra(r: Regra) {
  const quando = [r.texto ? `Descrição contém “${r.texto}”` : "Qualquer descrição", SENTIDO[r.sentido]];
  if (r.valor_min && r.valor_max) quando.push(`valor de ${brl(r.valor_min)} a ${brl(r.valor_max)}`);
  else if (r.valor_min) quando.push(`valor a partir de ${brl(r.valor_min)}`);
  else if (r.valor_max) quando.push(`valor até ${brl(r.valor_max)}`);
  if (r.conta_nome) quando.push(r.conta_nome);
  const entao =
    r.acao === "criar"
      ? `cria o lançamento em “${r.plano_conta_nome}” e baixa`
      : `baixa o lançamento em aberto de valor igual${parseNum(r.tolerancia) > 0 ? ` (tolerância ${brl(r.tolerancia)})` : ""}`;
  return `${quando.join(" · ")} → ${entao}`;
}

type Estado = {
  nome: string;
  conta: string;
  texto: string;
  sentido: "entrada" | "saida" | "ambos";
  min: string;
  max: string;
  tol: string;
  acao: "criar" | "baixar";
  plano: string;
  centro: string;
  forma: string;
  descLanc: string;
  auto: boolean;
  ativa: boolean;
};

const vazio: Estado = { nome: "", conta: "", texto: "", sentido: "saida", min: "", max: "", tol: "", acao: "criar", plano: "", centro: "", forma: "", descLanc: "", auto: false, ativa: true };

function doRegra(r: Regra): Estado {
  return {
    nome: r.nome,
    conta: r.conta_id ?? "",
    texto: r.texto,
    sentido: r.sentido,
    min: r.valor_min,
    max: r.valor_max,
    tol: parseNum(r.tolerancia) > 0 ? r.tolerancia : "",
    acao: r.acao,
    plano: r.plano_conta_id ?? "",
    centro: r.centro_custo_id ?? "",
    forma: r.forma_pagamento_id ?? "",
    descLanc: r.descricao_lancamento,
    auto: r.automatica,
    ativa: r.ativa,
  };
}

/** Cadastro de uma regra salva. `inicial` preenche o formulário (edição, ou nova regra criada a partir de uma linha do extrato). */
export function RegraModal({ regra, inicial, nota, onClose, onSaved }: { regra?: Regra; inicial?: Partial<Estado>; nota?: string; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const contas = useFinContas();
  const plano = useFinPlano();
  const formas = useFinFormas();
  const centros = useCentros();
  const [f, setF] = useState<Estado>(() => ({ ...vazio, ...(regra ? doRegra(regra) : {}), ...inicial }));
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const [salvando, setSalvando] = useState(false);
  const set = <K extends keyof Estado>(k: K, v: Estado[K]) => setF((x) => ({ ...x, [k]: v }));
  const tipo = f.sentido === "entrada" ? "receber" : "pagar";
  const planos = contasDoPlano(plano.data, tipo);
  const formasOk = (formas.data ?? []).filter((x) => x.ativo && (x.disponivel_em === "pagar_receber" || x.disponivel_em === tipo));
  const forma = f.forma || formasOk.find((x) => x.tipo === "transferencia")?.id || formasOk[0]?.id || "";
  const planoOk = planos.some((p) => p.id === f.plano) ? f.plano : "";

  const salvar = async () => {
    setErros({});
    setSalvando(true);
    const body: RegraIn = {
      versao: regra?.atualizado_em,
      nome: f.nome,
      conta_id: f.conta || undefined,
      ativa: f.ativa,
      texto: f.texto,
      sentido: f.acao === "criar" && f.sentido === "ambos" ? "saida" : f.sentido,
      valor_min: f.min,
      valor_max: f.max,
      tolerancia: f.acao === "baixar" ? f.tol : "",
      acao: f.acao,
      plano_conta_id: f.acao === "criar" ? planoOk || undefined : undefined,
      centro_custo_id: f.acao === "criar" ? f.centro || undefined : undefined,
      forma_pagamento_id: f.acao === "criar" ? forma || undefined : undefined,
      descricao_lancamento: f.acao === "criar" ? f.descLanc : "",
      automatica: f.auto,
    };
    try {
      if (regra) await api.call(api.client.PUT("/financeiro/conciliacao/regras/{id}", { params: { path: { id: regra.id } }, body }));
      else await api.call(api.client.POST("/financeiro/conciliacao/regras", { body }));
      onSaved();
    } catch (e) {
      const acao = acaoDoConflito(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    } finally {
      setSalvando(false);
    }
  };

  return (
    <Modal
      open
      onClose={onClose}
      title={regra ? "Editar regra de conciliação" : "Nova regra de conciliação"}
      wide
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={salvar} disabled={salvando || !f.nome.trim()} data-testid="regra-salvar">
            Salvar regra
          </button>
        </>
      }
    >
      {nota && <p style={{ margin: "0 0 12px", color: "var(--text-2)" }}>{nota}</p>}
      {erros._ && <div className="conc-aviso warn">{erros._}</div>}
      <ErroApoio consultas={[[contas, OQUE.contas], [plano, OQUE.plano], [formas, OQUE.formas], [centros, OQUE.centros]]} />
      <div className="fgrid g2" data-testid="regra-form">
        <Field label="Nome" req span={2} error={erros.nome}>
          <Input value={f.nome} onChange={(e) => set("nome", e.target.value)} maxLength={80} data-testid="regra-nome" />
        </Field>
        <Field label="Conta bancária" error={erros.conta_id}>
          <Select value={f.conta} onChange={(e) => set("conta", e.target.value)} placeholder="Todas as contas" options={(contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
        </Field>
        <Field label="Sentido da linha do banco" error={erros.sentido}>
          <Select
            value={f.sentido}
            onChange={(e) => set("sentido", e.target.value as Estado["sentido"])}
            options={[
              { value: "saida", label: "Saída (pagamento)" },
              { value: "entrada", label: "Entrada (recebimento)" },
              ...(f.acao === "baixar" ? [{ value: "ambos", label: "Entrada ou saída" }] : []),
            ]}
            data-testid="regra-sentido"
          />
        </Field>
        <h4 style={{ gridColumn: "1 / -1", margin: "6px 0 0", fontSize: 13 }}>Condições da regra</h4>
        <Field label="A descrição do banco contém" span={2} error={erros.texto} hint="Sem diferenciar maiúsculas e acentos.">
          <Input value={f.texto} onChange={(e) => set("texto", e.target.value)} maxLength={100} placeholder="Ex.: TARIFA" data-testid="regra-texto" />
        </Field>
        <Field label="Valor a partir de (R$)" error={erros.valor_min}>
          <Input inputMode="decimal" value={f.min} onChange={(e) => set("min", e.target.value)} placeholder="0,00" data-testid="regra-min" />
        </Field>
        <Field label="Valor até (R$)" error={erros.valor_max}>
          <Input inputMode="decimal" value={f.max} onChange={(e) => set("max", e.target.value)} placeholder="100,00" data-testid="regra-max" />
        </Field>
        <h4 style={{ gridColumn: "1 / -1", margin: "6px 0 0", fontSize: 13 }}>Então</h4>
        <Field label="Ação" span={2} error={erros.acao}>
          <Select
            value={f.acao}
            onChange={(e) => {
              const acao = e.target.value as Estado["acao"];
              setF((x) => ({ ...x, acao, sentido: acao === "criar" && x.sentido === "ambos" ? "saida" : x.sentido }));
            }}
            options={[
              { value: "criar", label: "Criar o lançamento e baixar" },
              { value: "baixar", label: "Baixar um lançamento em aberto de valor igual" },
            ]}
            data-testid="regra-acao"
          />
        </Field>
        {f.acao === "criar" ? (
          <>
            <Field label="Categoria (plano de contas)" req error={erros.plano_conta_id}>
              <SelectBusca value={planoOk} onChange={(e) => set("plano", e.target.value)} placeholder="Selecione" options={planos.map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="regra-plano" />
            </Field>
            <Field label="Centro de custo" error={erros.centro_custo_id}>
              <Select value={f.centro} onChange={(e) => set("centro", e.target.value)} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
            </Field>
            <Field label="Forma de pagamento" req error={erros.forma_pagamento_id}>
              <Select value={forma} onChange={(e) => set("forma", e.target.value)} options={formasOk.map((x) => ({ value: x.id, label: x.nome }))} data-testid="regra-forma" />
            </Field>
            <Field label="Descrição do lançamento" error={erros.descricao_lancamento} hint="Vazio = o texto do banco.">
              <Input value={f.descLanc} onChange={(e) => set("descLanc", e.target.value)} maxLength={200} />
            </Field>
          </>
        ) : (
          <Field label="Tolerância (R$)" span={2} error={erros.tolerancia} hint="Diferença aceita entre o valor do banco e o saldo do lançamento. A diferença é registrada como desconto ou juros na baixa.">
            <Input inputMode="decimal" value={f.tol} onChange={(e) => set("tol", e.target.value)} placeholder="0,05" data-testid="regra-tolerancia" />
          </Field>
        )}
        <div className="fin-bool" style={{ gridColumn: "1 / -1", display: "grid", gap: 10 }}>
          <label style={{ display: "flex", gap: 10, alignItems: "center", minHeight: 44 }}>
            <Switch checked={f.auto} onChange={(v) => set("auto", v)} label="Aplicar automaticamente nas próximas importações" />
            <span>
              Aplicar automaticamente nas próximas importações
              <small style={{ display: "block", color: "var(--text-3)" }}>{f.auto ? "A linha é importada já conciliada (é possível desfazer o lote). A baixa de lançamento em aberto só se aplica com um único candidato." : "Desativado: apenas sugere, e você aceita."}</small>
            </span>
          </label>
          {regra && (
            <label style={{ display: "flex", gap: 10, alignItems: "center", minHeight: 44 }}>
              <Switch checked={f.ativa} onChange={(v) => set("ativa", v)} label="Regra ativa" />
              <span>Regra ativa</span>
            </label>
          )}
        </div>
      </div>
    </Modal>
  );
}

export function ConciliacaoRegras() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [edit, setEdit] = useState<Regra | "nova" | null>(null);
  const pode = can("financeiro.baixar");
  const lista = useQuery({ queryKey: ["fin-regras-conc"], queryFn: () => api.call(api.client.GET("/financeiro/conciliacao/regras", { params: { query: {} } })) });
  const regras = lista.data ?? [];
  const refresh = () => qc.invalidateQueries({ queryKey: ["fin-regras-conc"] });
  const erro = (e: unknown) => toast(msgErroSimples(e), "erro", acaoDoConflito(e, refresh));

  const mover = async (i: number, d: -1 | 1) => {
    const ids = regras.map((r) => r.id);
    [ids[i], ids[i + d]] = [ids[i + d], ids[i]];
    try {
      qc.setQueryData(["fin-regras-conc"], await api.call(api.client.POST("/financeiro/conciliacao/regras/ordem", { body: { ids } })));
    } catch (e) {
      erro(e);
    }
  };
  const alternar = async (r: Regra) => {
    try {
      await api.call(
        api.client.PUT("/financeiro/conciliacao/regras/{id}", {
          params: { path: { id: r.id } },
          body: {
            versao: r.atualizado_em, nome: r.nome, conta_id: r.conta_id ?? undefined, ativa: !r.ativa, texto: r.texto, sentido: r.sentido, valor_min: r.valor_min, valor_max: r.valor_max, tolerancia: r.tolerancia, acao: r.acao,
            plano_conta_id: r.plano_conta_id ?? undefined, centro_custo_id: r.centro_custo_id ?? undefined, forma_pagamento_id: r.forma_pagamento_id ?? undefined, pessoa_id: r.pessoa_id ?? undefined,
            descricao_lancamento: r.descricao_lancamento, automatica: r.automatica,
          },
        }),
      );
      refresh();
    } catch (e) {
      erro(e);
    }
  };
  const excluir = async (r: Regra) => {
    if (!(await confirm("Excluir a regra?", `“${r.nome}” deixa de ser aplicada. As linhas já resolvidas por ela continuam conciliadas.`, "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/financeiro/conciliacao/regras/{id}", { params: { path: { id: r.id } } }));
      toast("Regra excluída");
      refresh();
    } catch (e) {
      erro(e);
    }
  };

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
        {pode && (
          <div className="actions">
            <button className="btn primary" onClick={() => setEdit("nova")} data-testid="regra-nova">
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
        vazio={regras.length === 0 ? (
          <Empty
            title="Nenhuma regra ainda"
            text="Salve uma regra a partir de uma linha do extrato (“descrição contém TARIFA → despesa”) para que as próximas importações sejam resolvidas automaticamente."
            action={pode ? <button className="btn primary" onClick={() => setEdit("nova")}>Nova regra</button> : undefined}
          />
        ) : null}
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
              {pode && (
                <div className="regra-a">
                  <button className="btn ghost icon-btn" aria-label="Subir na ordem" disabled={i === 0} onClick={() => mover(i, -1)} data-testid="regra-subir">
                    <ArrowUp className="ic" />
                  </button>
                  <button className="btn ghost icon-btn" aria-label="Descer na ordem" disabled={i === regras.length - 1} onClick={() => mover(i, 1)} data-testid="regra-descer">
                    <ArrowDown className="ic" />
                  </button>
                  <Switch checked={r.ativa} onChange={() => alternar(r)} label={r.ativa ? `Pausar ${r.nome}` : `Ativar ${r.nome}`} />
                  <button className="btn ghost icon-btn" aria-label={`Editar ${r.nome}`} onClick={() => setEdit(r)} data-testid="regra-editar">
                    <PencilSimple className="ic" />
                  </button>
                  <button className="btn ghost icon-btn" aria-label={`Excluir ${r.nome}`} onClick={() => excluir(r)} data-testid="regra-excluir">
                    <Trash className="ic" />
                  </button>
                </div>
              )}
            </div>
          ))}
        </div>
      </CorpoDaLista>
      {edit && (
        <RegraModal
          regra={edit === "nova" ? undefined : edit}
          onClose={() => setEdit(null)}
          onSaved={() => {
            setEdit(null);
            toast("Regra salva");
            refresh();
          }}
        />
      )}
      {node}
    </>
  );
}
