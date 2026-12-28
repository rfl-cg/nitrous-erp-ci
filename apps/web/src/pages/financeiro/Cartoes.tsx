import type { Schemas } from "@nitrous/api-client";
import { CreditCard, PencilSimple, Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { msgErro } from "../../lib/erro";
import { brl, digits } from "../../lib/format";
import { useCentros } from "../../lib/listas-apoio";
import { OQUE } from "../../lib/nomes-apoio";
import { porcentagem } from "../../lib/numeros";
import { api, useCan } from "../../lib/session";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { erroDoDetalhe, ErroApoio, ErroCarregar } from "../../ui/ErroCarregar";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { useModoUI } from "../../shell/modo-ui";
import { Empty, Field, Input, Modal, Select, Spinner, ThAcoes, useConfirm, useToast } from "../../ui/ui";
import { useAcaoUnica } from "../../ui/useAcaoUnica";
import { dataBRd, errosDe, FinTabs, hoje, useFinContas, useFinPlano, contasDoPlano } from "./comum";
import { SelectBusca } from "../../ui/SelectBusca";

type Cartao = Schemas["CartaoEmpresa"];
type Fatura = Schemas["FaturaCartao"];

const STATUS_FATURA: Record<string, { rotulo: string; cor: string }> = {
  aberta: { rotulo: "Aberta", cor: "roxo" },
  fechada: { rotulo: "Fechada", cor: "amarelo" },
  paga: { rotulo: "Paga", cor: "verde" },
};
const mesDaRef = (ref: string) => `${ref.slice(5, 7)}/${ref.slice(0, 4)}`;

function SeloFatura({ status }: { status: string }) {
  const s = STATUS_FATURA[status] ?? { rotulo: status, cor: "cinza" };
  return <span className={`status sit-${s.cor}`}>{s.rotulo}</span>;
}

export function Cartoes() {
  const can = useCan();
  const qc = useQueryClient();
  const cartoes = useQuery({ queryKey: ["fin-cartoes"], queryFn: () => api.call(api.client.GET("/financeiro/cartoes")) });
  const [filtro, setFiltro] = useState("");
  const faturas = useQuery({
    queryKey: ["fin-faturas", filtro],
    queryFn: () => api.call(api.client.GET("/financeiro/cartoes/faturas", { params: { query: { cartao_id: filtro || undefined } } })),
  });
  const [editar, setEditar] = useState<Cartao | "novo" | null>(null);
  const [compra, setCompra] = useState<Cartao | null>(null);
  const [fatura, setFatura] = useState<string | null>(null);
  const recarregar = () => {
    qc.invalidateQueries({ queryKey: ["fin-cartoes"] });
    qc.invalidateQueries({ queryKey: ["fin-faturas"] });
    qc.invalidateQueries({ queryKey: ["fin-fatura"] });
    qc.invalidateQueries({ queryKey: ["pagar"] }); // chave-dinamica: [tipo, "lista", …] em financeiro/Lancamentos.tsx
    qc.invalidateQueries({ queryKey: ["fin-contas"] });
  };
  const lista = cartoes.data ?? [];
  const itensFaturas = faturas.data?.items ?? [];

  return (
    <>
      <div className="page-head fin-cab reveal">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>Cartões de crédito</h1>
        </div>
        {can("financeiro.auxiliares.criar") && (
          <button className="btn primary" onClick={() => setEditar("novo")} data-testid="novo-cartao">
            <Plus className="ic" /> Novo cartão
          </button>
        )}
      </div>
      <FinTabs />
      <div className="fin-banner reveal">
        <CreditCard className="ic" />
        <div>
          <b>As compras no cartão ficam na fatura aberta; ao fechar, a fatura vira uma única conta a pagar.</b> A despesa é lançada na DRE na compra, e a saída do caixa ocorre no pagamento da fatura, sem contagem em duplicidade.
        </div>
      </div>

      <CorpoDaLista
        q={cartoes}
        oque="os cartões"
        vazio={lista.length === 0 ? <Empty icon={<CreditCard className="ic" />} title="Nenhum cartão cadastrado" text="Cadastre o cartão da empresa com o dia de fechamento, o de vencimento e o limite." /> : null}
      >
        <div className="cartoes-grade reveal">
          {lista.map((c) => {
            const limite = Number(c.limite);
            const razao = limite > 0 ? Math.min(1, Number(c.limite_usado) / limite) : 0;
            return (
              <section className="fsec cartao-card" key={c.id} data-testid="cartao-card">
                <header>
                  <h2>
                    {c.nome} {!c.ativo && <span className="status sit-cinza">Inativo</span>}
                  </h2>
                  <p>
                    Fecha dia {c.dia_fechamento} · vence dia {c.dia_vencimento}
                  </p>
                </header>
                {limite > 0 ? (
                  <div>
                    <div className="cartao-limite" role="img" aria-label={`Limite usado: ${porcentagem(razao)}`}>
                      <span style={{ width: `${razao * 100}%` }} />
                    </div>
                    <div className="cartao-valores">
                      <span>
                        Usado <b className="num">{brl(c.limite_usado)}</b>
                      </span>
                      <span>
                        Disponível <b className="num" data-testid="limite-disponivel">{brl(c.limite_disponivel)}</b>
                      </span>
                    </div>
                  </div>
                ) : (
                  <p className="hint">
                    Sem limite definido. Em uso: <b className="num">{brl(c.limite_usado)}</b>
                  </p>
                )}
                <div className="cartao-acoes">
                  {can("financeiro.pagar.criar") && c.ativo && (
                    <button className="btn primary" onClick={() => setCompra(c)} data-testid="lancar-compra">
                      Lançar compra
                    </button>
                  )}
                  {can("financeiro.auxiliares.editar") && (
                    <button className="btn ghost" onClick={() => setEditar(c)}>
                      Editar
                    </button>
                  )}
                </div>
              </section>
            );
          })}
        </div>
      </CorpoDaLista>

      <section className="fsec reveal" style={{ marginTop: 18 }}>
        <header>
          <h2>Faturas</h2>
          <p>Abertas recebem compras; fechadas já são conta a pagar</p>
        </header>
        {lista.length > 1 && (
          <div className="fgrid g4" style={{ marginBottom: 12 }}>
            <Field label="Cartão">
              <Select value={filtro} onChange={(e) => setFiltro(e.target.value)} placeholder="Todos" options={lista.map((c) => ({ value: c.id, label: c.nome }))} />
            </Field>
          </div>
        )}
        <CorpoDaLista
          q={faturas}
          oque="as faturas"
          vazio={itensFaturas.length === 0 ? <Empty icon={<CreditCard className="ic" />} title="Nenhuma fatura ainda" text="A primeira compra lançada no cartão abre a fatura." /> : null}
        >
          <TabelaResponsiva
            rotulo="Faturas do cartão"
            semEnvoltorioDesktop
            className="table-wrap"
            colunas={[
              { id: "mes", label: "Fatura", prioridade: 1 },
              { id: "cartao", label: "Cartão", prioridade: 2 },
              { id: "fechamento", label: "Fecha em", prioridade: 3 },
              { id: "vencimento", label: "Vence em", prioridade: 1 },
              { id: "status", label: "Situação", prioridade: 1 },
              { id: "total", label: "Total", prioridade: 1 },
              { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
            ]}
          >
            <table data-testid="tabela-faturas">
              <thead>
                <tr>
                  <th>Fatura</th>
                  <th>Cartão</th>
                  <th>Fecha em</th>
                  <th>Vence em</th>
                  <th>Situação</th>
                  <th className="r">Total</th>
                  <ThAcoes />
                </tr>
              </thead>
              <tbody>
                {itensFaturas.map((f) => (
                  <tr key={f.id} data-testid="linha-fatura">
                    <td className="num">{mesDaRef(f.ref)}</td>
                    <td>{f.cartao_nome}</td>
                    <td className="num">{dataBRd(f.fechamento)}</td>
                    <td className="num">{dataBRd(f.vencimento)}</td>
                    <td>
                      <SeloFatura status={f.status} />
                    </td>
                    <td className="r num">{brl(f.total)}</td>
                    <td className="r">
                      <button className="btn ghost" onClick={() => setFatura(f.id)} data-testid="abrir-fatura">
                        Abrir
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </TabelaResponsiva>
        </CorpoDaLista>
      </section>

      {editar && <CartaoModal inicial={editar === "novo" ? null : editar} onClose={() => setEditar(null)} onSaved={() => (setEditar(null), recarregar())} />}
      {compra && <CompraModal cartao={compra} onClose={() => setCompra(null)} onSaved={() => (setCompra(null), recarregar())} />}
      {fatura && <FaturaModal id={fatura} onClose={() => setFatura(null)} onChanged={recarregar} />}
    </>
  );
}

function CartaoModal({ inicial, onClose, onSaved }: { inicial: Cartao | null; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const contas = useFinContas();
  const [f, setF] = useState({
    nome: inicial?.nome ?? "",
    fecha: String(inicial?.dia_fechamento ?? ""),
    vence: String(inicial?.dia_vencimento ?? ""),
    limite: inicial && Number(inicial.limite) > 0 ? inicial.limite : "",
    conta: inicial?.conta_pagamento_id ?? "",
    ativo: inicial?.ativo ?? true,
  });
  const [erros, setErros] = useState<Record<string, string>>({});
  const set = (k: keyof typeof f, v: string | boolean) => setF((x) => ({ ...x, [k]: v }));
  const salvar = async () => {
    setErros({});
    const body: Schemas["CartaoEmpresaInput"] = {
      nome: f.nome,
      dia_fechamento: Number(f.fecha),
      dia_vencimento: Number(f.vence),
      limite: f.limite || undefined,
      conta_pagamento_id: f.conta || undefined,
      ativo: f.ativo,
      versao: inicial?.atualizado_em,
    };
    try {
      if (inicial) await api.call(api.client.PUT("/financeiro/cartoes/{id}", { params: { path: { id: inicial.id } }, body }));
      else await api.call(api.client.POST("/financeiro/cartoes", { body }));
      toast(inicial ? "Cartão atualizado" : "Cartão cadastrado");
      onSaved();
    } catch (e) {
      setErros(errosDe(e));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar);
  return (
    <Modal
      open
      onClose={onClose}
      title={inicial ? "Editar cartão" : "Novo cartão"}
      footer={
        <>
          <button className="btn ghost cartao-btn" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary cartao-btn" onClick={executar} disabled={ocupado} data-testid="salvar-cartao">
            {inicial ? "Atualizar" : "Cadastrar"}
          </button>
        </>
      }
    >
      <ErroApoio consultas={[[contas, OQUE.contas]]} />
      {erros._ && <div className="note warn">{erros._}</div>}
      <div className="fgrid g4">
        <Field label="Nome do cartão" req span={2} error={erros.nome}>
          <Input value={f.nome} onChange={(e) => set("nome", e.target.value)} data-testid="cartao-nome" />
        </Field>
        <Field label="Dia do fechamento" req error={erros.dia_fechamento} hint="Mês sem esse dia fecha no último dia">
          <Input inputMode="numeric" value={f.fecha} onChange={(e) => set("fecha", digits(e.target.value, 2))} data-testid="cartao-fecha" />
        </Field>
        <Field label="Dia do vencimento" req error={erros.dia_vencimento} hint="Antes do fechamento, é lançado no mês seguinte">
          <Input inputMode="numeric" value={f.vence} onChange={(e) => set("vence", digits(e.target.value, 2))} data-testid="cartao-vence" />
        </Field>
        <Field label="Limite (R$)" error={erros.limite} hint="Vazio = sem controle de limite">
          <Input inputMode="decimal" value={f.limite} onChange={(e) => set("limite", e.target.value)} data-testid="cartao-limite" />
        </Field>
        <Field label="Conta que paga a fatura" span={2} error={erros.conta_pagamento_id} hint="Sugerida no momento do pagamento">
          <Select value={f.conta} onChange={(e) => set("conta", e.target.value)} placeholder="Selecionar no pagamento" options={(contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
        </Field>
        {inicial && (
          <Field label="Situação">
            <Select value={f.ativo ? "1" : "0"} onChange={(e) => set("ativo", e.target.value === "1")} options={[{ value: "1", label: "Ativo" }, { value: "0", label: "Inativo" }]} />
          </Field>
        )}
      </div>
    </Modal>
  );
}

function CompraModal({ cartao, onClose, onSaved }: { cartao: Cartao; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const plano = useFinPlano();
  const centros = useCentros();
  const [f, setF] = useState({ data: hoje(), descricao: "", valor: "", plano: "", centro: "", parcelas: "1" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const set = (k: keyof typeof f, v: string) => setF((x) => ({ ...x, [k]: v }));
  const salvar = async () => {
    setErros({});
    const body: Schemas["CompraCartaoInput"] = {
      data: f.data,
      descricao: f.descricao,
      valor: f.valor,
      plano_conta_id: f.plano,
      centro_custo_id: f.centro || undefined,
      parcelas: Number(f.parcelas) || 1,
    };
    try {
      await api.call(api.client.POST("/financeiro/cartoes/{id}/itens", { params: { path: { id: cartao.id } }, body }));
      toast("Compra lançada na fatura");
      onSaved();
    } catch (e) {
      setErros(errosDe(e));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar);
  return (
    <Modal
      open
      wide
      onClose={onClose}
      title={`Lançar compra no cartão ${cartao.nome}`}
      footer={
        <>
          <button className="btn ghost cartao-btn" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary cartao-btn" onClick={executar} disabled={ocupado} data-testid="salvar-compra">
            Lançar
          </button>
        </>
      }
    >
      <ErroApoio consultas={[[plano, OQUE.plano], [centros, OQUE.centros]]} />
      {erros._ && <div className="note warn">{erros._}</div>}
      <div className="fgrid g4">
        <Field label="Data da compra" req error={erros.data} hint="Após o fechamento, é lançada na fatura seguinte">
          <Input type="date" value={f.data} onChange={(e) => set("data", e.target.value)} />
        </Field>
        <Field label="Valor (R$)" req error={erros.valor}>
          <Input inputMode="decimal" value={f.valor} onChange={(e) => set("valor", e.target.value)} placeholder="0,00" data-testid="compra-valor" />
        </Field>
        <Field label="Parcelas" error={erros.parcelas} hint="Distribuído pelas faturas seguintes (n/N)">
          <Input inputMode="numeric" value={f.parcelas} onChange={(e) => set("parcelas", digits(e.target.value, 2))} data-testid="compra-parcelas" />
        </Field>
        <Field label="Descrição" req span={2} error={erros.descricao}>
          <Input value={f.descricao} onChange={(e) => set("descricao", e.target.value)} data-testid="compra-descricao" />
        </Field>
        <Field label="Plano de contas" req span={2} error={erros.plano_conta_id}>
          <SelectBusca value={f.plano} onChange={(e) => set("plano", e.target.value)} placeholder="Selecione" options={contasDoPlano(plano.data, "pagar").map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} data-testid="compra-plano" />
        </Field>
        <Field label="Centro de custo" error={erros.centro_custo_id}>
          <Select value={f.centro} onChange={(e) => set("centro", e.target.value)} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
        </Field>
      </div>
    </Modal>
  );
}

function FaturaModal({ id, onClose, onChanged }: { id: string; onClose: () => void; onChanged: () => void }) {
  const celular = useModoUI() === "celular";
  const can = useCan();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const contas = useFinContas();
  const q = useQuery({ queryKey: ["fin-fatura", id], queryFn: () => api.call(api.client.GET("/financeiro/cartoes/faturas/{id}", { params: { path: { id } } })) });
  // erro-silencioso: só sugere a conta que paga a fatura; sem ela a pessoa escolhe a conta na hora de pagar
  const cartoes = useQuery({ queryKey: ["fin-cartoes"], queryFn: () => api.call(api.client.GET("/financeiro/cartoes")) });
  const [pagando, setPagando] = useState(false);
  const [estornar, setEstornar] = useState<Schemas["FaturaCartaoItem"] | null>(null);
  const [editar, setEditar] = useState<Schemas["FaturaCartaoItem"] | null>(null);
  const [pg, setPg] = useState({ conta: "", data: hoje() });
  const [erros, setErros] = useState<Record<string, string>>({});
  const f: Fatura | undefined = q.data;
  const itensDaFatura = f?.itens ?? [];
  const sugerida = cartoes.data?.find((c) => c.id === f?.cartao_id)?.conta_pagamento_id ?? "";
  const depois = () => (q.refetch(), onChanged());
  const agir = async (acao: "fechar" | "reabrir") => {
    try {
      await api.call(api.client.POST(acao === "fechar" ? "/financeiro/cartoes/faturas/{id}/fechar" : "/financeiro/cartoes/faturas/{id}/reabrir", { params: { path: { id } } }));
      toast(acao === "fechar" ? "Fatura fechada: conta a pagar gerada" : "Fatura reaberta");
      depois();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const pagar = async () => {
    setErros({});
    try {
      await api.call(api.client.POST("/financeiro/cartoes/faturas/{id}/pagar", { params: { path: { id } }, body: { data: pg.data, conta_bancaria_id: pg.conta || sugerida || undefined } }));
      toast("Fatura paga");
      setPagando(false);
      depois();
    } catch (e) {
      setErros(errosDe(e));
    }
  };
  const excluir = async (it: Schemas["FaturaCartaoItem"]) => {
    const msg = it.parcelas > 1 ? "O parcelamento inteiro (todas as parcelas) é removido das faturas." : "O item é removido da fatura.";
    if (!(await confirm("Excluir o item?", msg, "Excluir", true))) return;
    try {
      await api.call(api.client.DELETE("/financeiro/cartoes/itens/{id}", { params: { path: { id: it.id } } }));
      toast("Item excluído");
      depois();
    } catch (e) {
      toast(msgErro(e), "erro");
    }
  };
  const { executar: executarAgir, ocupado: agindo } = useAcaoUnica(agir);
  const { executar: executarPagar, ocupado: pagandoAgora } = useAcaoUnica(pagar);
  return (
    <Modal
      open
      wide
      onClose={onClose}
      title={f ? `Fatura ${f.cartao_nome} ${mesDaRef(f.ref)}` : "Fatura"}
      footer={
        f && (
          <>
            <button className="btn ghost cartao-btn" onClick={onClose}>
              Fechar janela
            </button>
            {can("financeiro.pagar.editar") && f.status === "aberta" && (
              <button className="btn primary cartao-btn" onClick={() => executarAgir("fechar")} disabled={agindo} data-testid="fechar-fatura">
                Fechar fatura
              </button>
            )}
            {can("financeiro.pagar.editar") && f.status === "fechada" && (
              <button className="btn ghost cartao-btn" onClick={() => executarAgir("reabrir")} disabled={agindo} data-testid="reabrir-fatura">
                Reabrir
              </button>
            )}
            {can("financeiro.baixar") && f.status === "fechada" && (
              <button className="btn primary cartao-btn" onClick={() => setPagando(true)} data-testid="pagar-fatura">
                Pagar fatura
              </button>
            )}
          </>
        )
      }
    >
      {!f ? (
        erroDoDetalhe(q) ? <ErroCarregar q={q} oque="a fatura" /> : <Spinner />
      ) : (
        <>
          <ErroApoio consultas={[[contas, OQUE.contas]]} />
          <p className="hint">
            Fecha em {dataBRd(f.fechamento)} · vence em {dataBRd(f.vencimento)} · <SeloFatura status={f.status} />
            {f.paga_em && <> em {dataBRd(f.paga_em)}</>}
          </p>
          {/* no celular a lista vira cartões e o rodapé da tabela não vai junto: o total fica à vista aqui */}
          {celular && itensDaFatura.length > 0 && (
            <p className="hint">
              <b>Total da fatura</b>: <b className="num" data-testid="total-fatura">{brl(f.total)}</b>
            </p>
          )}
          {pagando && (
            <div className="fgrid g4" style={{ marginBottom: 12 }}>
              {erros._ && <div className="note warn">{erros._}</div>}
              <Field label="Pagar com a conta" error={erros.conta_bancaria_id}>
                <Select value={pg.conta || sugerida} onChange={(e) => setPg((x) => ({ ...x, conta: e.target.value }))} placeholder="A da fatura" options={(contas.data?.items ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} data-testid="pagar-conta" />
              </Field>
              <Field label="Data do pagamento" error={erros.data}>
                <Input type="date" value={pg.data} onChange={(e) => setPg((x) => ({ ...x, data: e.target.value }))} data-testid="pagar-data" />
              </Field>
              <div style={{ display: "flex", alignItems: "flex-end", gap: 8 }}>
                <button className="btn primary cartao-btn" onClick={executarPagar} disabled={pagandoAgora} data-testid="confirmar-pagamento">
                  Confirmar pagamento de {brl(f.total)}
                </button>
                <button className="btn ghost cartao-btn" onClick={() => setPagando(false)}>
                  Cancelar
                </button>
              </div>
            </div>
          )}
          {itensDaFatura.length === 0 ? (
            <Empty icon={<CreditCard className="ic" />} title="Nenhuma compra nesta fatura" />
          ) : (
            <TabelaResponsiva
              rotulo="Itens da fatura"
              semEnvoltorioDesktop
              className="table-wrap"
              colunas={[
                { id: "data", label: "Data", prioridade: 1 },
                { id: "descricao", label: "Descrição", prioridade: 1 },
                { id: "plano", label: "Plano de contas", prioridade: 3 },
                { id: "parcela", label: "Parcela", prioridade: 2 },
                { id: "valor", label: "Valor", prioridade: 1 },
                { id: "acoes", label: "Ações", prioridade: 1, papel: "acoes" },
              ]}
            >
              <table data-testid="itens-fatura">
                <thead>
                  <tr>
                    <th>Data</th>
                    <th>Descrição</th>
                    <th>Plano de contas</th>
                    <th>Parcela</th>
                    <th className="r">Valor</th>
                    <ThAcoes />
                  </tr>
                </thead>
                <tbody>
                  {itensDaFatura.map((it) => (
                    <tr key={it.id} data-testid="item-fatura">
                      <td className="num">{dataBRd(it.data)}</td>
                      <td>
                        {it.descricao} {it.natureza === "estorno" && <span className="status sit-verde">Estorno</span>}
                        {it.natureza === "credito" && <span className="status sit-verde">Crédito</span>}
                      </td>
                      <td>{it.plano_conta}</td>
                      <td className="num">{it.parcelas > 1 ? `${it.parcela}/${it.parcelas}` : "À vista"}</td>
                      <td className="r num">{it.natureza === "compra" ? brl(it.valor) : `-${brl(it.valor)}`}</td>
                      <td className="r">
                        {can("financeiro.pagar.criar") && it.natureza === "compra" && Number(it.restante) > 0 && (
                          <button className="btn ghost cartao-btn" onClick={() => setEstornar(it)} data-testid="estornar-item">
                            Estornar
                          </button>
                        )}
                        {can("financeiro.pagar.editar") && it.natureza !== "credito" && (
                          <button className="icon-btn" onClick={() => setEditar(it)} aria-label={`Editar ${it.descricao}`} data-testid="editar-item">
                            <PencilSimple className="ic" />
                          </button>
                        )}
                        {can("financeiro.pagar.editar") && f.status === "aberta" && it.natureza !== "credito" && (
                          <button className="icon-btn" onClick={() => excluir(it)} aria-label={`Excluir ${it.descricao}`}>
                            <Trash className="ic" />
                          </button>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
                <tfoot>
                  <tr>
                    <td colSpan={4}>
                      <b>Total da fatura</b>
                    </td>
                    <td className="r num" data-testid="total-fatura">
                      <b>{brl(f.total)}</b>
                    </td>
                    <td />
                  </tr>
                </tfoot>
              </table>
            </TabelaResponsiva>
          )}
        </>
      )}
      {estornar && <EstornoModal item={estornar} onClose={() => setEstornar(null)} onSaved={() => (setEstornar(null), depois())} />}
      {editar && <ItemModal item={editar} onClose={() => setEditar(null)} onSaved={() => (setEditar(null), depois())} />}
      {node}
    </Modal>
  );
}

function EstornoModal({ item, onClose, onSaved }: { item: Schemas["FaturaCartaoItem"]; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const [f, setF] = useState({ data: hoje(), valor: item.restante });
  const [erros, setErros] = useState<Record<string, string>>({});
  const salvar = async () => {
    setErros({});
    try {
      await api.call(api.client.POST("/financeiro/cartoes/itens/{id}/estorno", { params: { path: { id: item.id } }, body: { data: f.data, valor: f.valor } }));
      toast("Estorno lançado");
      onSaved();
    } catch (e) {
      setErros(errosDe(e));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar);
  return (
    <Modal
      open
      onClose={onClose}
      title={`Estornar ${item.descricao}`}
      footer={
        <>
          <button className="btn ghost cartao-btn" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary cartao-btn" onClick={executar} disabled={ocupado} data-testid="confirmar-estorno">
            Estornar
          </button>
        </>
      }
    >
      {erros._ && <div className="note warn">{erros._}</div>}
      <p className="hint">Resta estornar {brl(item.restante)}. Compra parcelada: o estorno total cancela as parcelas futuras ainda abertas; o parcial é distribuído entre as restantes.</p>
      <div className="fgrid g4">
        <Field label="Valor do estorno (R$)" req error={erros.valor}>
          <Input inputMode="decimal" value={f.valor} onChange={(e) => setF((x) => ({ ...x, valor: e.target.value }))} data-testid="estorno-valor" />
        </Field>
        <Field label="Data do estorno" error={erros.data} hint="Define a fatura que recebe o crédito">
          <Input type="date" value={f.data} onChange={(e) => setF((x) => ({ ...x, data: e.target.value }))} />
        </Field>
      </div>
    </Modal>
  );
}

function ItemModal({ item, onClose, onSaved }: { item: Schemas["FaturaCartaoItem"]; onClose: () => void; onSaved: () => void }) {
  const toast = useToast();
  const plano = useFinPlano();
  const centros = useCentros();
  const [f, setF] = useState({ descricao: item.descricao, plano: item.plano_conta_id, centro: item.centro_custo_id ?? "" });
  const [erros, setErros] = useState<Record<string, string>>({});
  const salvar = async () => {
    setErros({});
    try {
      await api.call(api.client.PUT("/financeiro/cartoes/itens/{id}", { params: { path: { id: item.id } }, body: { descricao: f.descricao, plano_conta_id: f.plano, centro_custo_id: f.centro || undefined } }));
      toast("Item atualizado");
      onSaved();
    } catch (e) {
      setErros(errosDe(e));
    }
  };
  const { executar, ocupado } = useAcaoUnica(salvar);
  return (
    <Modal
      open
      onClose={onClose}
      title={`Editar ${item.descricao}`}
      footer={
        <>
          <button className="btn ghost cartao-btn" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary cartao-btn" onClick={executar} disabled={ocupado} data-testid="salvar-item">
            Salvar
          </button>
        </>
      }
    >
      <ErroApoio consultas={[[plano, OQUE.plano], [centros, OQUE.centros]]} />
      {erros._ && <div className="note warn">{erros._}</div>}
      {item.parcelas > 1 && <p className="hint">A alteração aplica-se a todas as parcelas da compra. Com o financeiro fechado no mês, não é possível.</p>}
      <div className="fgrid g4">
        <Field label="Descrição" req span={2} error={erros.descricao}>
          <Input value={f.descricao} onChange={(e) => setF((x) => ({ ...x, descricao: e.target.value }))} />
        </Field>
        <Field label="Plano de contas" req span={2} error={erros.plano_conta_id}>
          <SelectBusca value={f.plano} onChange={(e) => setF((x) => ({ ...x, plano: e.target.value }))} options={contasDoPlano(plano.data, "pagar").map((p) => ({ value: p.id, label: `${p.codigo} - ${p.nome}` }))} />
        </Field>
        <Field label="Centro de custo" error={erros.centro_custo_id}>
          <Select value={f.centro} onChange={(e) => setF((x) => ({ ...x, centro: e.target.value }))} placeholder="Nenhum" options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} />
        </Field>
      </div>
    </Modal>
  );
}
