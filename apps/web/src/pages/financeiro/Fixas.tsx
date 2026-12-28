import { msgErroSimples } from "../../lib/erro";
import { acaoDoConflito } from "../../lib/versao-edicao";
import { BotaoAdicionarIA, valorDoRascunho } from "./AdicionarIA";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { CarregarMais, ContagemLista, TabelaResponsiva, } from "../../ui/ListaCartoes";
import { useColunasLista, type ColunaOpcional } from "../../ui/useColunasLista";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, estadoDaLista } from "../../ui/ErroCarregar";
import { useListaPaginada } from "../../lib/useListaPaginada";
import { Pause, PencilSimple, Play, Plus, Repeat, Trash } from "@phosphor-icons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { brl, plural } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { Empty, Field, Input, Modal, Popover, Select, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { contasDoPlano, dataBRd, EntidadeEscolhida, ENTIDADES, errosDe, FinTabs, hoje, n4, OQUE, useFinContas, useFinFormas, useFinPlano, useFinTabelasRateio, type EntidadeSel, type EntidadeTipo } from "./comum";
import { RateioModal, ResumoRateio, type LinhaRateio } from "./Rateio";
import { useCentros } from "../../lib/listas-apoio";
import { n2, parseNum } from "../../lib/numeros";
import { RAIZ_CAMADA, useIrParaErro } from "../../lib/ir-para-erro";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import { SelectBusca } from "../../ui/SelectBusca";

type Fixa = Schemas["ContaFixa"];
const UNIDADES = [
  { value: "dia", label: "dia(s)" },
  { value: "semana", label: "semana(s)" },
  { value: "mes", label: "mês(es)" },
  { value: "ano", label: "ano(s)" },
];
const SITUACAO: Record<string, { rotulo: string; cor: string }> = { ativa: { rotulo: "Ativa", cor: "verde" }, pausada: { rotulo: "Pausada", cor: "amarelo" }, encerrada: { rotulo: "Encerrada", cor: "cinza" } };

type Estado = {
  id?: string;
  versao?: string;
  descricao: string;
  valor: string;
  desconto: string;
  juros: string;
  entidadeTipo: EntidadeTipo;
  entidade: EntidadeSel | null;
  plano: string;
  centro: string;
  rateio: LinhaRateio[];
  competencia: string;
  forma: string;
  conta: string;
  intervalo: string;
  unidade: string;
  proximo: string;
  dias: string;
  repeticao: string;
  vezes: string;
  ate: string;
  agora: boolean;
  obs: string;
};

const novo = (): Estado => ({ descricao: "", valor: "", desconto: "", juros: "", entidadeTipo: "fornecedor", entidade: null, plano: "", centro: "", rateio: [], competencia: "", forma: "", conta: "", intervalo: "1", unidade: "mes", proximo: hoje(), dias: "5", repeticao: "sempre", vezes: "", ate: "", agora: true, obs: "" });

const COLUNAS_FIXAS: ColunaOpcional[] = [
  { id: "descricao", label: "Descrição", prioridade: 1 },
  { id: "fornecedor", label: "Fornecedor", prioridade: 2 },
  { id: "plano", label: "Plano de contas", prioridade: 3 },
  { id: "forma", label: "Pagamento", prioridade: 3, desligada: true },
  { id: "conta", label: "Conta bancária", prioridade: 3, desligada: true },
  { id: "repete", label: "Repete", prioridade: 2 },
  { id: "gera", label: "Gera", prioridade: 3 },
  { id: "proximo", label: "Próximo vencimento", prioridade: 1 },
  { id: "valor", label: "Valor", prioridade: 1 },
  { id: "situacao", label: "Situação", prioridade: 1 },
  { id: "loja", label: "Loja", prioridade: 3, desligada: true },
  { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
];

export function ContasFixas() {
  const can = useCan();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const { ver, colunas, menu: menuColunas } = useColunasLista("fin-fixas-colunas", COLUNAS_FIXAS);
  const [q, setQ] = useState("");
  const [sit, setSit] = useState("");
  const [edit, setEdit] = useState<Estado | null>(null);
  const lista = useListaPaginada(["fin-fixas", q, sit], (page, per_page) => api.call(api.client.GET("/financeiro/contas-fixas", { params: { query: { q: q || undefined, situacao: (sit || undefined) as never, page, per_page } } })));
  const itens = lista.data?.items ?? [];
  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["fin-fixas"] });
    qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
  };
  const acao = async (f: Fixa, que: "pausar" | "reativar" | "gerar-agora") => {
    try {
      const path = `/financeiro/contas-fixas/{id}/${que}` as "/financeiro/contas-fixas/{id}/pausar";
      await api.call(api.client.POST(path, { params: { path: { id: f.id } } }));
      toast(que === "pausar" ? "Conta fixa pausada" : que === "reativar" ? "Conta fixa reativada" : "Fatura gerada em Contas a pagar");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  const excluir = async (f: Fixa) => {
    if (!(await confirm(`Excluir "${f.descricao}"?`, "As faturas já geradas continuam em Contas a pagar.", "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/financeiro/contas-fixas/{id}", { params: { path: { id: f.id } } }));
      toast("Conta fixa excluída");
      recarregar();
    } catch (e) {
      toast(msgErroSimples(e), "erro");
    }
  };
  const editar = (f: Fixa) =>
    setEdit({
      id: f.id,
      versao: f.atualizado_em,
      descricao: f.descricao,
      valor: n2(parseNum(f.valor)),
      desconto: parseNum(f.desconto) ? n2(parseNum(f.desconto)) : "",
      juros: parseNum(f.juros) ? n2(parseNum(f.juros)) : "",
      entidadeTipo: f.funcionario_id ? "funcionario" : "fornecedor",
      entidade: f.pessoa_id || f.funcionario_id ? { id: (f.pessoa_id || f.funcionario_id)!, nome: f.entidade_nome, tipo: f.funcionario_id ? "funcionario" : "fornecedor" } : null,
      plano: f.plano_conta_id,
      centro: f.centro_custo_id ?? "",
      rateio: f.rateio.map((r) => ({ plano: r.plano_conta_id, centro: r.centro_custo_id ?? "", percentual: n4(parseNum(r.percentual)) })),
      competencia: f.competencia_fixa ? f.competencia : "",
      forma: f.forma_pagamento_id,
      conta: f.conta_bancaria_id,
      intervalo: String(f.intervalo),
      unidade: f.unidade,
      proximo: f.proximo_vencimento,
      dias: String(f.gerar_dias_antes),
      repeticao: f.repeticao,
      vezes: f.repeticao_vezes ? String(f.repeticao_vezes) : "",
      ate: f.repeticao_ate,
      agora: false,
      obs: f.observacao,
    });

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Contas fixas</h1>
          <ContagemLista lista={lista} />
        </div>
        <div className="actions">
          {menuColunas}
          {can("financeiro.pagar.criar") && (
            <BotaoAdicionarIA
              tipo="fixa"
              onPronto={(r) =>
                setEdit({
                  ...novo(),
                  descricao: r.descricao,
                  valor: valorDoRascunho(r),
                  entidade: r.pessoa ? { id: r.pessoa.id, nome: r.pessoa.nome, tipo: "fornecedor" } : null,
                  plano: r.plano?.id ?? "",
                  centro: r.centro?.id ?? "",
                  forma: r.forma?.id ?? "",
                  conta: r.conta?.id ?? "",
                  proximo: r.vencimento || hoje(),
                })
              }
            />
          )}
          {can("financeiro.pagar.criar") && (
            <button className="btn primary" onClick={() => setEdit(novo())} data-testid="nova-fixa">
              <Plus className="ic" />
              Nova conta fixa
            </button>
          )}
        </div>
      </div>
      <FinTabs />
      <div className="fin-banner reveal">
        <Repeat className="ic" />
        <div>
          <b>Pagamento gerado automaticamente.</b> Cadastre uma única vez as despesas recorrentes (aluguel, condomínio, assinaturas). A fatura de cada vencimento é incluída em Contas a pagar com a antecedência definida, sem prazo final, por um número de vezes ou até uma data. Uma conta pausada deixa de gerar faturas.
        </div>
      </div>
      <div className="toolbar reveal">
        <CampoBusca
          valor={q} aoMudar={setQ} rotulo="Buscar conta fixa" placeholder="Buscar por descrição"
          sugestoes={{
            buscar: async (t, signal) => (await api.call(api.client.GET("/financeiro/contas-fixas", { params: { query: { q: t, situacao: (sit || undefined) as never, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (f) => ({ titulo: f.descricao, detalhe: f.entidade_nome, colunas: [{ titulo: "Valor", valor: brl(parseNum(f.valor) + parseNum(f.juros) - parseNum(f.desconto)) }] }),
            abrir: (f) => (can("financeiro.pagar.editar") ? editar(f) : setQ(f.descricao)),
          }}
        />
        <Select value={sit} onChange={(e) => setSit(e.target.value)} placeholder="Todas as situações" options={Object.entries(SITUACAO).map(([value, s]) => ({ value, label: s.rotulo }))} aria-label="Situação" />
      </div>
      <AvisoAtualizar q={lista} />
      <CorpoDaLista
        q={lista}
        oque="as contas fixas"
        vazio={itens.length === 0 ? (
          <Empty
            icon={<Repeat className="ic" />}
            title="Nenhuma conta fixa cadastrada"
            text="Cadastre uma única vez as despesas recorrentes, como aluguel, condomínio e assinaturas. O sistema gera o pagamento no intervalo definido."
            action={can("financeiro.pagar.criar") && <button className="btn primary" onClick={() => setEdit(novo())}>Nova conta fixa</button>}
          />
        ) : null}
      >
        <TabelaResponsiva rotulo="Contas fixas" paginada className="table-wrap reveal" colunas={colunas}>
          <table>
            <thead>
              <tr>
                {ver("descricao") && <th>Descrição</th>}
                {ver("fornecedor") && <th>Fornecedor</th>}
                {ver("plano") && <th>Plano de contas</th>}
                {ver("forma") && <th>Pagamento</th>}
                {ver("conta") && <th>Conta bancária</th>}
                {ver("repete") && <th>Repete</th>}
                {ver("gera") && <th>Gera</th>}
                {ver("proximo") && <th>Próximo vencimento</th>}
                {ver("valor") && <th className="r">Valor</th>}
                {ver("situacao") && <th>Situação</th>}
                {ver("loja") && <th>Loja</th>}
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {itens.map((f) => {
                const s = SITUACAO[f.situacao];
                return (
                  <tr key={f.id} data-testid="linha-fixa">
                    {ver("descricao") && (
                      <td>
                        <b>{f.descricao}</b>
                        <small className="muted" style={{ display: "block" }}>{f.gerados} {plural(f.gerados, "fatura gerada", "faturas geradas")}</small>
                      </td>
                    )}
                    {ver("fornecedor") && <td>{f.entidade_nome || <span className="muted">—</span>}</td>}
                    {ver("plano") && (
                      <td>
                        {f.plano_conta_codigo} {f.plano_conta_nome}
                        {f.rateio.length > 0 && <small className="muted" style={{ display: "block" }} data-testid="fixa-rateada">rateada em {f.rateio.length} {plural(f.rateio.length, "linha", "linhas")}</small>}
                      </td>
                    )}
                    {ver("forma") && <td>{f.forma_nome}</td>}
                    {ver("conta") && <td>{f.conta_bancaria_nome}</td>}
                    {ver("repete") && (
                      <td>
                        a cada {f.intervalo} {UNIDADES.find((u) => u.value === f.unidade)?.label}
                        <small className="muted" style={{ display: "block" }}>{f.repeticao === "sempre" ? "para sempre" : f.repeticao === "vezes" ? `${f.repeticao_vezes} vezes` : `até ${dataBRd(f.repeticao_ate)}`}</small>
                      </td>
                    )}
                    {ver("gera") && <td>{f.gerar_dias_antes} {plural(f.gerar_dias_antes, "dia", "dias")} antes</td>}
                    {ver("proximo") && <td className="num">{f.situacao === "encerrada" ? <span className="muted">—</span> : dataBRd(f.proximo_vencimento)}</td>}
                    {ver("valor") && <td className="r num">{brl(parseNum(f.valor) + parseNum(f.juros) - parseNum(f.desconto))}</td>}
                    {ver("situacao") && (
                      <td>
                        <span className={`status sit-${s.cor}`}>{s.rotulo}</span>
                      </td>
                    )}
                    {ver("loja") && <td>{f.loja_nome || <span className="muted">—</span>}</td>}
                    <td>
                      <div className="row-act">
                        {can("financeiro.pagar.editar") && (
                          <button className="icon-btn" aria-label={`Editar ${f.descricao}`} onClick={() => editar(f)}>
                            <PencilSimple className="ic" />
                          </button>
                        )}
                        <Popover
                          align="right"
                          trigger={({ toggle, ref, open }) => (
                            <button ref={ref} className="icon-btn" onClick={toggle} aria-expanded={open} aria-label={`Mais ações de ${f.descricao}`}>
                              <Play className="ic" />
                            </button>
                          )}
                        >
                          {(close) => (
                            <>
                              {f.situacao === "ativa" && can("financeiro.pagar.criar") && (
                                <button className="it" onClick={() => (close(), acao(f, "gerar-agora"))}>
                                  <Plus className="ic" />
                                  Gerar a próxima fatura agora
                                </button>
                              )}
                              {f.situacao === "ativa" && can("financeiro.pagar.editar") && (
                                <button className="it" onClick={() => (close(), acao(f, "pausar"))}>
                                  <Pause className="ic" />
                                  Pausar
                                </button>
                              )}
                              {f.situacao === "pausada" && can("financeiro.pagar.editar") && (
                                <button className="it" onClick={() => (close(), acao(f, "reativar"))}>
                                  <Play className="ic" />
                                  Reativar
                                </button>
                              )}
                              {can("financeiro.pagar.excluir") && (
                                <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), excluir(f))}>
                                  <Trash className="ic" />
                                  Excluir
                                </button>
                              )}
                            </>
                          )}
                        </Popover>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </TabelaResponsiva>
      </CorpoDaLista>
      {/* ContagemLista já diz «200 de N» no título; o aviso do CarregarMais repetiria */}
      {estadoDaLista(lista, itens.length === 0) === "ok" && <CarregarMais lista={lista} avisarCorte={false} />}
      {edit && <FixaModal inicial={edit} onClose={() => setEdit(null)} onSaved={() => (setEdit(null), recarregar())} />}
      {node}
    </>
  );
}

function FixaModal({ inicial, onClose, onSaved }: { inicial: Estado; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const me = useMe();
  const plano = useFinPlano();
  const centros = useCentros();
  const formas = useFinFormas();
  const contas = useFinContas();
  const tabelas = useFinTabelasRateio();
  const [rateioAberto, setRateioAberto] = useState(false);
  const [f, setF] = useState<Estado>(inicial);
  const [erros, setErros] = useState<Record<string, string>>({});
  const irParaErro = useIrParaErro(undefined, RAIZ_CAMADA);
  const set = <K extends keyof Estado>(k: K, v: Estado[K]) => setF((x) => ({ ...x, [k]: v }));
  const lojaId = me.data?.loja_atual?.id;
  const contasLoja = (contas.data?.items ?? []).filter((c) => c.ativo && (!lojaId || c.loja_ids.includes(lojaId)));
  const formasPagar = (formas.data ?? []).filter((x) => x.ativo && (x.disponivel_em === "pagar_receber" || x.disponivel_em === "pagar"));
  const salvar = async () => {
    setErros({});
    const body: Schemas["ContaFixaInput"] = {
      versao: f.versao,
      descricao: f.descricao,
      valor: f.valor,
      desconto: f.desconto || undefined,
      juros: f.juros || undefined,
      pessoa_id: f.entidade && f.entidade.tipo !== "funcionario" ? f.entidade.id : undefined,
      funcionario_id: f.entidade && f.entidade.tipo === "funcionario" ? f.entidade.id : undefined,
      plano_conta_id: f.rateio.length ? undefined : f.plano || undefined,
      centro_custo_id: f.rateio.length ? undefined : f.centro || undefined,
      rateio: f.rateio.length ? f.rateio.map((r) => ({ plano_conta_id: r.plano, centro_custo_id: r.centro || undefined, percentual: r.percentual })) : undefined,
      competencia: f.competencia || undefined,
      competencia_fixa: !!f.competencia,
      forma_pagamento_id: f.forma || formasPagar[0]?.id || "",
      conta_bancaria_id: f.conta || contasLoja[0]?.id || "",
      intervalo: Number(f.intervalo) || 1,
      unidade: f.unidade as never,
      proximo_vencimento: f.proximo,
      gerar_dias_antes: Number(f.dias),
      repeticao: f.repeticao as never,
      repeticao_vezes: f.repeticao === "vezes" ? Number(f.vezes) || 0 : undefined,
      repeticao_ate: f.repeticao === "ate" ? f.ate : undefined,
      gerar_agora: f.id ? undefined : f.agora,
      observacao: f.obs || undefined,
    };
    try {
      if (f.id) await api.call(api.client.PUT("/financeiro/contas-fixas/{id}", { params: { path: { id: f.id } }, body }));
      else await api.call(api.client.POST("/financeiro/contas-fixas", { body }));
      toast("Conta fixa salva");
      onSaved();
    } catch (e) {
      const acao = acaoDoConflito(e);
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else {
        setErros(errosDe(e));
        irParaErro();
      }
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar); // ROB-84: o duplo clique em «Salvar» não manda dois pedidos
  return (
    <Modal
      open
      wide
      onClose={onClose}
      title={f.id ? "Editar conta fixa" : "Nova conta fixa"}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={executar} disabled={ocupado} aria-busy={ocupado} data-testid="salvar-fixa">
            {f.id ? "Atualizar" : "Cadastrar"}
          </button>
        </>
      }
    >
      {erros._ && <div className="note warn">{erros._}</div>}
      <ErroApoio consultas={[[plano, OQUE.plano], [centros, OQUE.centros], [formas, OQUE.formas], [contas, OQUE.contas]]} />
      <div className="fgrid g4">
        <Field label="Descrição da conta fixa" req span={2} error={erros.descricao}>
          <Input value={f.descricao} onChange={(e) => set("descricao", e.target.value)} data-testid="fixa-descricao" />
        </Field>
        <Field label="Valor de cada fatura (R$)" req error={erros.valor}>
          <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} data-testid="fixa-valor" />
        </Field>
        <Field label="Tipo de cadastro">
          <Select value={f.entidadeTipo} onChange={(e) => setF({ ...f, entidadeTipo: e.target.value as EntidadeTipo, entidade: null })} options={ENTIDADES} />
        </Field>
        <Field como="grupo" label="Fornecedor" span={2} error={erros.pessoa_id}>
          <EntidadeEscolhida
            tipo={f.entidadeTipo}
            escolhida={f.entidade}
            onPick={(p) => set("entidade", p)}
            onLimpar={() => set("entidade", null)}
            rotulo="Alterar"
            espalhado
          />
        </Field>
        {f.rateio.length === 0 && (
          <>
            <Field label="Plano de contas" req span={2} error={erros.plano_conta_id}>
              <SelectBusca value={f.plano} onChange={(e) => set("plano", e.target.value)} placeholder="Selecione" options={contasDoPlano(plano.data, "pagar").map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="fixa-plano" />
            </Field>
            <Field label="Centro de custo">
              <Select value={f.centro} onChange={(e) => set("centro", e.target.value)} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
            </Field>
          </>
        )}
        <Field label="Data de competência" error={erros.competencia} hint="Da próxima fatura. Vazio = o vencimento de cada uma">
          <Input type="date" value={f.competencia} onChange={(e) => set("competencia", e.target.value)} data-testid="fixa-competencia" />
        </Field>
        <div style={{ gridColumn: "1 / -1" }}>
          {f.rateio.length > 0 && <ResumoRateio linhas={f.rateio} valor={parseNum(f.valor)} erro={erros.rateio} rotulo="Rateio da conta fixa" />}
          <button type="button" className="btn" onClick={() => setRateioAberto(true)} data-testid="fixa-ratear">
            Ratear{f.rateio.length > 0 ? ` (${f.rateio.length})` : ""}
          </button>
          {f.rateio.length > 0 && <small className="muted" style={{ display: "block", marginTop: 4 }}>Aplica-se às faturas geradas a partir de agora; as existentes não são alteradas.</small>}
        </div>
        <Field label="Forma de pagamento" req error={erros.forma_pagamento_id}>
          <Select value={f.forma || formasPagar[0]?.id || ""} onChange={(e) => set("forma", e.target.value)} options={formasPagar.map((x) => ({ value: x.id, label: x.nome }))} />
        </Field>
        <Field label="Conta bancária" req error={erros.conta_bancaria_id}>
          <Select value={f.conta || contasLoja[0]?.id || ""} onChange={(e) => set("conta", e.target.value)} options={contasLoja.map((c) => ({ value: c.id, label: c.nome }))} />
        </Field>
        <Field label="Ocorrência: a cada" req>
          <Input inputMode="numeric" value={f.intervalo} onChange={(e) => set("intervalo", e.target.value)} />
        </Field>
        <Field label="Unidade">
          <Select value={f.unidade} onChange={(e) => set("unidade", e.target.value)} options={UNIDADES} />
        </Field>
        <Field label={f.id ? "Próximo vencimento" : "Primeiro vencimento"} req error={erros.proximo_vencimento}>
          <Input type="date" value={f.proximo} onChange={(e) => set("proximo", e.target.value)} />
        </Field>
        <Field label="Gerar o pagamento (dias antes)" error={erros.gerar_dias_antes}>
          <Input inputMode="numeric" value={f.dias} onChange={(e) => set("dias", e.target.value)} />
        </Field>
        <Field label="Número de repetições" req>
          <Select value={f.repeticao} onChange={(e) => set("repeticao", e.target.value)} options={[{ value: "sempre", label: "Para sempre" }, { value: "vezes", label: "Um número de vezes" }, { value: "ate", label: "Até uma data" }]} />
        </Field>
        {f.repeticao === "vezes" && (
          <Field label="Número de vezes" req error={erros.repeticao_vezes}>
            <Input inputMode="numeric" value={f.vezes} onChange={(e) => set("vezes", e.target.value)} />
          </Field>
        )}
        {f.repeticao === "ate" && (
          <Field label="Data de término" req error={erros.repeticao_ate}>
            <Input type="date" value={f.ate} onChange={(e) => set("ate", e.target.value)} />
          </Field>
        )}
        <Field label="Desconto (R$)">
          <Input inputMode="decimal" value={f.desconto} onChange={(e) => set("desconto", e.target.value)} placeholder="0,00" />
        </Field>
        <Field label="Juros (R$)">
          <Input inputMode="decimal" value={f.juros} onChange={(e) => set("juros", e.target.value)} placeholder="0,00" />
        </Field>
        <Field label="Observação" span={4}>
          <Input value={f.obs} onChange={(e) => set("obs", e.target.value)} />
        </Field>
      </div>
      {!f.id && (
        <label className="fin-bool" style={{ marginTop: 12 }}>
          <label>
            <input type="checkbox" checked={f.agora} onChange={(e) => set("agora", e.target.checked)} />
            Gerar a primeira fatura agora (incluída em Contas a pagar ao salvar a conta fixa)
          </label>
        </label>
      )}
      {rateioAberto && (
        <RateioModal
          tipo="pagar"
          titulo="Ratear a conta fixa"
          valor={parseNum(f.valor)}
          inicial={f.rateio.length ? f.rateio : [{ plano: f.plano, centro: f.centro, percentual: "100,00" }]}
          consulta={tabelas}
          onClose={() => setRateioAberto(false)}
          onSave={(r) => (set("rateio", r), setRateioAberto(false))}
        />
      )}
    </Modal>
  );
}
