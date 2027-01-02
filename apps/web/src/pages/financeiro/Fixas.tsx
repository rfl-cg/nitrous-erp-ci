import { BotaoAdicionarIA } from "./AdicionarIA";
import { CarregarMais, ContagemLista, TabelaResponsiva } from "../../ui/ListaCartoes";
import { useColunasLista } from "../../ui/useColunasLista";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar, ErroApoio, estadoDaLista } from "../../ui/ErroCarregar";
import { Pause, PencilSimple, Play, Plus, Repeat, Trash } from "@phosphor-icons/react";
import { lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { brl, plural } from "../../lib/format";
import { api } from "../../lib/session";
import { Empty, Field, Input, Modal, Popover, Select, ThAcoes } from "../../ui/ui";
import { contasDoPlano, dataBRd, EntidadeEscolhida, ENTIDADES, FinTabs, OQUE, type EntidadeTipo } from "./comum";
import { RateioModal, ResumoRateio } from "./Rateio";
import { parseNum } from "../../lib/numeros";
import { CampoBusca, MAX_SUGESTOES } from "../../ui/CampoBusca";
import { SelectBusca } from "../../ui/SelectBusca";
import {
  COLUNAS_FIXAS,
  fixaDeRascunho,
  fixaNova,
  SITUACAO_FIXA,
  UNIDADES_FIXA,
  useContasFixas,
  useFixaForm,
  valorLiquidoFixa,
  type EstadoFixa,
} from "./fixas-regras";

const FixasCelular = lazy(() => import("./celular/FixasCelular"));

export function ContasFixas() {
  return <VistaPorModo celular={<FixasCelular />} mesa={<ContasFixasMesa />} />;
}

function ContasFixasMesa() {
  const st = useContasFixas(false);
  const { ver, colunas, menu: menuColunas } = useColunasLista("fin-fixas-colunas", COLUNAS_FIXAS);

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Contas fixas</h1>
          <ContagemLista lista={st.lista} />
        </div>
        <div className="actions">
          {menuColunas}
          {st.can("financeiro.pagar.criar") && <BotaoAdicionarIA tipo="fixa" onPronto={(r) => st.setEdit(fixaDeRascunho(r))} />}
          {st.can("financeiro.pagar.criar") && (
            <button className="btn primary" onClick={() => st.setEdit(fixaNova())} data-testid="nova-fixa">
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
          valor={st.q}
          aoMudar={st.setQ}
          rotulo="Buscar conta fixa"
          placeholder="Buscar por descrição"
          sugestoes={{
            buscar: async (t, signal) =>
              (await api.call(api.client.GET("/financeiro/contas-fixas", { params: { query: { q: t, situacao: (st.sit || undefined) as never, page: 1, per_page: MAX_SUGESTOES } }, signal }))).items ?? [],
            linha: (f) => ({ titulo: f.descricao, detalhe: f.entidade_nome, colunas: [{ titulo: "Valor", valor: brl(valorLiquidoFixa(f)) }] }),
            abrir: (f) => (st.can("financeiro.pagar.editar") ? st.editar(f) : st.setQ(f.descricao)),
          }}
        />
        <Select
          value={st.sit}
          onChange={(e) => st.setSit(e.target.value)}
          placeholder="Todas as situações"
          options={Object.entries(SITUACAO_FIXA).map(([value, s]) => ({ value, label: s.rotulo }))}
          aria-label="Situação"
        />
      </div>
      <AvisoAtualizar q={st.lista} />
      <CorpoDaLista
        q={st.lista}
        oque="as contas fixas"
        vazio={
          st.itens.length === 0 ? (
            <Empty
              icon={<Repeat className="ic" />}
              title="Nenhuma conta fixa cadastrada"
              text="Cadastre uma única vez as despesas recorrentes, como aluguel, condomínio e assinaturas. O sistema gera o pagamento no intervalo definido."
              action={st.can("financeiro.pagar.criar") && <button className="btn primary" onClick={() => st.setEdit(fixaNova())}>Nova conta fixa</button>}
            />
          ) : null
        }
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
              {st.itens.map((f) => {
                const s = SITUACAO_FIXA[f.situacao];
                return (
                  <tr key={f.id} data-testid="linha-fixa">
                    {ver("descricao") && (
                      <td>
                        <b>{f.descricao}</b>
                        <small className="muted" style={{ display: "block" }}>
                          {f.gerados} {plural(f.gerados, "fatura gerada", "faturas geradas")}
                        </small>
                      </td>
                    )}
                    {ver("fornecedor") && <td>{f.entidade_nome || <span className="muted">—</span>}</td>}
                    {ver("plano") && (
                      <td>
                        {f.plano_conta_codigo} {f.plano_conta_nome}
                        {f.rateio.length > 0 && (
                          <small className="muted" style={{ display: "block" }} data-testid="fixa-rateada">
                            rateada em {f.rateio.length} {plural(f.rateio.length, "linha", "linhas")}
                          </small>
                        )}
                      </td>
                    )}
                    {ver("forma") && <td>{f.forma_nome}</td>}
                    {ver("conta") && <td>{f.conta_bancaria_nome}</td>}
                    {ver("repete") && (
                      <td>
                        a cada {f.intervalo} {UNIDADES_FIXA.find((u) => u.value === f.unidade)?.label}
                        <small className="muted" style={{ display: "block" }}>
                          {f.repeticao === "sempre" ? "para sempre" : f.repeticao === "vezes" ? `${f.repeticao_vezes} vezes` : `até ${dataBRd(f.repeticao_ate)}`}
                        </small>
                      </td>
                    )}
                    {ver("gera") && (
                      <td>
                        {f.gerar_dias_antes} {plural(f.gerar_dias_antes, "dia", "dias")} antes
                      </td>
                    )}
                    {ver("proximo") && <td className="num">{f.situacao === "encerrada" ? <span className="muted">—</span> : dataBRd(f.proximo_vencimento)}</td>}
                    {ver("valor") && <td className="r num">{brl(valorLiquidoFixa(f))}</td>}
                    {ver("situacao") && (
                      <td>
                        <span className={`status sit-${s.cor}`}>{s.rotulo}</span>
                      </td>
                    )}
                    {ver("loja") && <td>{f.loja_nome || <span className="muted">—</span>}</td>}
                    <td>
                      <div className="row-act">
                        {st.can("financeiro.pagar.editar") && (
                          <button className="icon-btn" aria-label={`Editar ${f.descricao}`} onClick={() => st.editar(f)}>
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
                              {f.situacao === "ativa" && st.can("financeiro.pagar.criar") && (
                                <button className="it" onClick={() => (close(), void st.acao(f, "gerar-agora"))}>
                                  <Plus className="ic" />
                                  Gerar a próxima fatura agora
                                </button>
                              )}
                              {f.situacao === "ativa" && st.can("financeiro.pagar.editar") && (
                                <button className="it" onClick={() => (close(), void st.acao(f, "pausar"))}>
                                  <Pause className="ic" />
                                  Pausar
                                </button>
                              )}
                              {f.situacao === "pausada" && st.can("financeiro.pagar.editar") && (
                                <button className="it" onClick={() => (close(), void st.acao(f, "reativar"))}>
                                  <Play className="ic" />
                                  Reativar
                                </button>
                              )}
                              {st.can("financeiro.pagar.excluir") && (
                                <button className="it" style={{ color: "var(--danger)" }} onClick={() => (close(), void st.excluir(f))}>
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
      {estadoDaLista(st.lista, st.itens.length === 0) === "ok" && <CarregarMais lista={st.lista} avisarCorte={false} />}
      {st.edit && <FixaModal inicial={st.edit} onClose={() => st.setEdit(null)} onSaved={() => (st.setEdit(null), st.recarregar())} />}
      {st.confirmNode}
    </>
  );
}

function FixaModal({ inicial, onClose, onSaved }: { inicial: EstadoFixa; onClose: () => void; onSaved: () => void }) {
  const form = useFixaForm(inicial, onSaved, onClose);
  const { f, set, setF, erros, contasLoja, formasPagar } = form;
  return (
    <Modal
      open
      wide
      onClose={form.fechar}
      title={f.id ? "Editar conta fixa" : "Nova conta fixa"}
      footer={
        <>
          <button className="btn ghost" onClick={form.fechar}>
            Cancelar
          </button>
          <button className="btn primary" onClick={form.executar} disabled={form.ocupado} aria-busy={form.ocupado} data-testid="salvar-fixa">
            {f.id ? "Atualizar" : "Cadastrar"}
          </button>
        </>
      }
    >
      {erros._ && <div className="note warn">{erros._}</div>}
      <ErroApoio
        consultas={[
          [form.plano, OQUE.plano],
          [form.centros, OQUE.centros],
          [form.formas, OQUE.formas],
          [form.contas, OQUE.contas],
        ]}
      />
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
          <EntidadeEscolhida tipo={f.entidadeTipo} escolhida={f.entidade} onPick={(p) => set("entidade", p)} onLimpar={() => set("entidade", null)} rotulo="Alterar" espalhado />
        </Field>
        {f.rateio.length === 0 && (
          <>
            <Field label="Plano de contas" req span={2} error={erros.plano_conta_id}>
              <SelectBusca
                value={f.plano}
                onChange={(e) => set("plano", e.target.value)}
                placeholder="Selecione"
                options={contasDoPlano(form.plano.data, "pagar").map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))}
                data-testid="fixa-plano"
              />
            </Field>
            <Field label="Centro de custo">
              <Select value={f.centro} onChange={(e) => set("centro", e.target.value)} placeholder="Nenhum" options={(form.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
            </Field>
          </>
        )}
        <Field label="Data de competência" error={erros.competencia} hint="Da próxima fatura. Vazio = o vencimento de cada uma">
          <Input type="date" value={f.competencia} onChange={(e) => set("competencia", e.target.value)} data-testid="fixa-competencia" />
        </Field>
        <div style={{ gridColumn: "1 / -1" }}>
          {f.rateio.length > 0 && <ResumoRateio linhas={f.rateio} valor={parseNum(f.valor)} erro={erros.rateio} rotulo="Rateio da conta fixa" />}
          <button type="button" className="btn" onClick={() => form.setRateioAberto(true)} data-testid="fixa-ratear">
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
          <Select value={f.unidade} onChange={(e) => set("unidade", e.target.value)} options={UNIDADES_FIXA} />
        </Field>
        <Field label={f.id ? "Próximo vencimento" : "Primeiro vencimento"} req error={erros.proximo_vencimento}>
          <Input type="date" value={f.proximo} onChange={(e) => set("proximo", e.target.value)} />
        </Field>
        <Field label="Gerar o pagamento (dias antes)" error={erros.gerar_dias_antes}>
          <Input inputMode="numeric" value={f.dias} onChange={(e) => set("dias", e.target.value)} />
        </Field>
        <Field label="Número de repetições" req>
          <Select
            value={f.repeticao}
            onChange={(e) => set("repeticao", e.target.value)}
            options={[
              { value: "sempre", label: "Para sempre" },
              { value: "vezes", label: "Um número de vezes" },
              { value: "ate", label: "Até uma data" },
            ]}
          />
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
      {form.rateioAberto && (
        <RateioModal
          tipo="pagar"
          titulo="Ratear a conta fixa"
          valor={parseNum(f.valor)}
          inicial={f.rateio.length ? f.rateio : [{ plano: f.plano, centro: f.centro, percentual: "100,00" }]}
          consulta={form.tabelas}
          onClose={() => form.setRateioAberto(false)}
          onSave={(r) => (set("rateio", r), form.setRateioAberto(false))}
        />
      )}
    </Modal>
  );
}
