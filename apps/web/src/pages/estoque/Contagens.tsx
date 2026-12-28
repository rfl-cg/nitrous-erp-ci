import { CelulaProduto } from "../../ui/LinhaProduto";
import { msgErroSimples, msgErroLeitura } from "../../lib/erro";
import { RodapePaginacao } from "../../ui/Paginacao";
import { type Schemas } from "@nitrous/api-client";
import { ArrowLeft, Barcode, CalendarBlank, CheckCircle, ClockCounterClockwise, DownloadSimple, Funnel, Plus, ShieldCheck, Warning, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useState } from "react";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { lerTodasAsPaginas, salvarCsv } from "../../lib/csv";
import { brl, dataHoraBR } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { useModoUI } from "../../shell/modo-ui";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar } from "../../ui/ErroCarregar";
import { Field, Modal, Motivo, Spinner, useConfirm, useToast, ThAcoes } from "../../ui/ui";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { LinkLinha } from "../../ui/LinkLinha";
import { useExportarCsv } from "../../ui/useExportarCsv";
import { EstoqueTabs, periodoDoMes, PeriodoPicker, VazioPeriodo, type Periodo } from "./comum";
import { ContagemCiclicaPainel, RodadaCiclica } from "./ContagemCiclica";
import { qtd } from "../../lib/numeros";
import "./contagens.css";

// Estoque › Contagens (LX-08): a visão da gerência. Quem conta (no celular, Modo vendedor › Contagem de estoque) não vê o saldo; aqui aparece o saldo
// do sistema na hora do bip, o que se vendeu no meio, o contado e a diferença (em unidades e em R$ pelo custo), e se precisa da aprovação.

type Resumo = Schemas["ContagemResumo"];
type Item = Schemas["ContagemItem"];

const STATUS: Record<string, { l: string; c: string }> = {
  aberta: { l: "Aberta", c: "s-wait" },
  fechada: { l: "Fechada", c: "s-ok" },
  desfeita: { l: "Desfeita", c: "s-draft" },
  cancelada: { l: "Cancelada", c: "s-cancel" },
};
const SITUACAO: Record<string, { l: string; c: string }> = {
  bateu: { l: "Conferido", c: "s-draft" },
  diferenca: { l: "Diferença", c: "s-wait" },
  aprovar: { l: "Precisa aprovar", c: "s-cancel" },
  ajustada: { l: "Ajustada", c: "s-ok" },
  desfeita: { l: "Desfeita", c: "s-draft" },
};

const sinal = (v: string) => (Number(v) > 0 ? `+${qtd(v)}` : Number(v) < 0 ? `−${qtd(v.replace("-", ""))}` : "0");
const reais = (v: string) => (v === "" ? "—" : Number(v) === 0 ? "—" : `${Number(v) > 0 ? "+" : "−"}${brl(Math.abs(Number(v)))}`);
const classeSinal = (v: string) => (Number(v) > 0 ? "pos-t" : Number(v) < 0 ? "neg-t" : "");
const nomeItem = (i: Pick<Item, "nome" | "variacao">) => (i.variacao ? `${i.nome} · ${i.variacao}` : i.nome);

const ContagensCelular = lazy(() => import("./celular/ContagensCelular"));
const ContagemVerCelular = lazy(() => import("./celular/ContagemVerCelular"));

export function ContagensLista() {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <ContagensCelular />
    </Suspense>
  ) : (
    <ContagensListaDeMesa />
  );
}

function ContagensListaDeMesa() {
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const me = useMe();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const [periodo, setPeriodo] = useState<Periodo>(periodoDoMes());
  const [page, setPage] = useState(1);
  const [abrir, setAbrir] = useState(false);
  const [nome, setNome] = useState("");
  const [area, setArea] = useState("");
  const [salvando, setSalvando] = useState(false);
  const loja = me.data?.loja_atual?.id;
  const filtros = { loja_id: loja, de: periodo.de || undefined, ate: periodo.ate || undefined };
  const q = useQuery({
    queryKey: ["contagens", loja, periodo.de, periodo.ate, page, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/contagens", { params: { query: { ...filtros, page, per_page: registrosPorPagina } } })),
    placeholderData: keepPreviousData,
    enabled: !!loja,
  });
  const itens = q.data?.items ?? [];
  const fechadas = itens.filter((c) => c.status === "fechada" || c.status === "desfeita");
  const soma = (f: (c: Resumo) => number) => fechadas.reduce((t, c) => t + f(c), 0);
  const produtos = soma((c) => c.produtos);
  const comDif = soma((c) => c.com_diferenca);
  const bateram = produtos ? Math.round(((produtos - comDif) / produtos) * 100) : null; // guarda-arred: % inteiro, não é dinheiro
  const verCustos = can("relatorios.custos.ver");
  const sobra = soma((c) => Number(c.sobra || 0));
  const perda = soma((c) => Number(c.perda || 0));

  const criar = async () => {
    setSalvando(true);
    try {
      const c = await api.call(api.client.POST("/contagens", { body: { nome: nome.trim(), area: area.trim() || undefined } }));
      setAbrir(false);
      setNome("");
      setArea("");
      // Navega antes de esperar a lista: no toque, a folha fechada volta uma entrada
      // do histórico se nenhuma rota nova tiver sido gravada (ui/layers.ts), e isso
      // desfazia a ida para a contagem quando a recarga da lista demorava.
      toast(`Contagem nº ${c.numero} aberta`);
      void nav({ to: "/estoque/contagens/$id", params: { id: c.id } });
      void qc.invalidateQueries({ queryKey: ["contagens"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível abrir a contagem agora."), "erro");
    } finally {
      setSalvando(false);
    }
  };

  const { exportar, exportando } = useExportarCsv(async () => {
    const linhas = [["Nº", "Contagem", "Área", "Aberta em", "Situação", "Produtos", "Com divergência", ...(verCustos ? ["Sobra", "Perda"] : [])]];
    const contagens = await lerTodasAsPaginas((page, per_page) => api.call(api.client.GET("/contagens", { params: { query: { ...filtros, page, per_page } } })), { porPagina: 200, avisar: toast });
    for (const c of contagens) {
      linhas.push([String(c.numero), c.nome, c.area, dataHoraBR(c.iniciada_em), STATUS[c.status]!.l,
        String(c.produtos), String(c.com_diferenca), ...(verCustos ? [c.sobra, c.perda] : [])]);
    }
    salvarCsv(linhas, "contagens.csv");
  }, "Não foi possível exportar as contagens.");

  const total = q.data?.total ?? 0;
  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Estoque</div>
          <h1>Contagens</h1>
        </div>
        <div className="actions">
          <PeriodoPicker valor={periodo} onChange={(p) => (setPeriodo(p), setPage(1))} />
          <button type="button" className="btn" onClick={() => void exportar()} disabled={!total || exportando}>
            <DownloadSimple className="ic" />{exportando ? "Exportando…" : "Exportar"}
          </button>
          {can("estoque.contagens.contar") && (
            <Link to="/campo/contagem" className="btn" data-testid="contagem-contar-agora">
              <Barcode className="ic" />
              Contar agora
            </Link>
          )}
          {can("estoque.contagens.gerir") && (
            <button className="btn primary" onClick={() => setAbrir(true)} data-testid="contagem-nova">
              <Plus className="ic plus" />
              Nova contagem
            </button>
          )}
        </div>
      </div>
      <EstoqueTabs />
      <ContagemCiclicaPainel loja={loja} />
      {fechadas.length > 0 && (
        <div className="stats reveal" data-testid="contagens-resumo">
          <div className="stat"><div className="l">Produtos contados</div><div className="v num">{produtos}</div></div>
          <div className="stat"><div className="l">Conferem com o sistema</div><div className="v num">{bateram === null ? "—" : `${bateram}%`}</div></div>
          {verCustos && <div className="stat"><div className="l">Sobra</div><div className="v num pos-t">{sobra ? `+${brl(sobra)}` : brl(0)}</div></div>}
          {verCustos && <div className="stat"><div className="l">Perda</div><div className="v num neg-t">{perda ? `−${brl(Math.abs(perda))}` : brl(0)}</div></div>}
        </div>
      )}
      <AvisoAtualizar q={q} />
      <CorpoDaLista
        q={q}
        oque="as contagens"
        vazio={total === 0 ? (
          <VazioPeriodo
            periodo={periodo}
            ultimoEm={q.data?.ultimo_em}
            oque="contagem de estoque"
            artigo="a"
            onVer={setPeriodo}
            icon={<CalendarBlank className="ic" />}
            acao={can("estoque.contagens.gerir") && <button className="btn primary" onClick={() => setAbrir(true)}><Plus className="ic" />Abrir uma contagem</button>}
          />
        ) : null}
      >
        <TabelaResponsiva rotulo="Contagens"
          className="table-wrap reveal"
          colunas={[{ id: "n", label: "Nº", prioridade: 1 }, { id: "c", label: "Contagem", prioridade: 1, principal: true }, { id: "d", label: "Aberta em", prioridade: 2 }, { id: "p", label: "Produtos", prioridade: 2 }, { id: "x", label: "Com divergência", prioridade: 2 }, { id: "s", label: "Sobra", prioridade: 3 }, { id: "pe", label: "Perda", prioridade: 3 }, { id: "st", label: "Situação", prioridade: 1 }]}
        >
          <table data-testid="contagens-tabela">
            <thead>
              <tr>
                <th>Nº</th>
                <th>Contagem</th>
                <th>Aberta em</th>
                <th className="r">Produtos</th>
                <th className="r">Com divergência</th>
                <th className="r">Sobra</th>
                <th className="r">Perda</th>
                <th>Situação</th>
              </tr>
            </thead>
            <tbody>
              {itens.map((c, k) => (
                <tr key={c.id} style={{ ["--i" as string]: k }} {...linhaClicavel(() => void nav({ to: "/estoque/contagens/$id", params: { id: c.id } }), { href: `/estoque/contagens/${c.id}` })} data-testid="contagem-linha">
                  <td className="mono">{c.numero}</td>
                  <td>
                    <b><LinkLinha href={`/estoque/contagens/${c.id}`}>{c.nome}</LinkLinha></b>
                    {c.area && <small className="muted"> · {c.area}</small>}
                  </td>
                  <td>{dataHoraBR(c.iniciada_em)}</td>
                  <td className="r num">{c.produtos}</td>
                  <td className="r num">{c.status === "fechada" || c.status === "desfeita" ? c.com_diferenca : "—"}</td>
                  <td className={`r num ${classeSinal(c.sobra)}`}>{c.sobra ? reais(c.sobra) : "—"}</td>
                  <td className={`r num ${classeSinal(c.perda)}`}>{c.perda ? reais(c.perda) : "—"}</td>
                  <td><span className={`status ${STATUS[c.status]!.c}`}>{STATUS[c.status]!.l}</span></td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      </CorpoDaLista>
      <RodapePaginacao pagina={page} total={total} tamanho={registrosPorPagina} paginar={setPage} nome="contagens" esconder="tudo" />

      <Modal
        open={abrir}
        onClose={() => setAbrir(false)}
        title="Nova contagem"
        footer={
          <>
            <button className="btn ghost" onClick={() => setAbrir(false)}>Cancelar</button>
            <button className="btn primary" disabled={!nome.trim() || salvando} onClick={() => void criar()} data-testid="contagem-criar">Abrir contagem</button>
          </>
        }
      >
        <div className="fgrid">
          <Field label="Nome" req span={2}>
            <input value={nome} onChange={(e) => setNome(e.target.value)} maxLength={80} placeholder="Ex.: Inventário de novembro" autoFocus data-testid="contagem-nome" />
          </Field>
          <Field label="Área ou corredor" span={2} hint="Opcional. Aparece para quem vai contar.">
            <input value={area} onChange={(e) => setArea(e.target.value)} maxLength={80} placeholder="Ex.: Corredor 1" />
          </Field>
        </div>
        <p className="muted" style={{ marginBottom: 0 }}>A contagem é cega: quem conta não vê o saldo do sistema. O estoque só é alterado no fechamento da contagem.</p>
      </Modal>
    </>
  );
}

export function ContagemVer({ id }: { id: string }) {
  return useModoUI() === "celular" ? (
    <Suspense fallback={<Spinner />}>
      <ContagemVerCelular id={id} />
    </Suspense>
  ) : (
    <ContagemVerDeMesa id={id} />
  );
}

function ContagemVerDeMesa({ id }: { id: string }) {
  const can = useCan();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const { confirm, node } = useConfirm();
  const [soDif, setSoDif] = useState(false);
  const [ocupado, setOcupado] = useState("");
  const q = useQuery({
    queryKey: ["contagem", id],
    queryFn: () => api.call(api.client.GET("/contagens/{id}", { params: { path: { id } } })),
    refetchInterval: (c) => (c.state.data?.status === "aberta" ? 10_000 : false),
    placeholderData: keepPreviousData,
  });
  const c = q.data;
  const recarregar = () => Promise.all([qc.invalidateQueries({ queryKey: ["contagem", id] }), qc.invalidateQueries({ queryKey: ["contagens"] }), qc.invalidateQueries({ queryKey: ["contagem-ciclica"] }), qc.invalidateQueries({ queryKey: ["movimentacoes"] }), qc.invalidateQueries({ queryKey: ["posicao"] })]);
  const fazer = async (chave: string, f: () => Promise<unknown>, ok: string) => {
    setOcupado(chave);
    try {
      await f();
      await recarregar();
      toast(ok);
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível concluir agora."), "erro");
    } finally {
      setOcupado("");
    }
  };

  if (q.isLoading) return <Spinner />;
  if (q.isError || !c) return <div className="page-head"><h1>Contagem</h1><p className="muted">{msgErroLeitura(q.error, "Não encontramos esta contagem.")}</p></div>;

  const aberta = c.status === "aberta";
  const fechada = c.status === "fechada";
  const motivoFechar = c.pendentes_aprovacao > 0 ? "Aprove ou reconte os produtos com divergência significativa" : c.itens.length === 0 ? "Nenhum item contado ainda" : undefined;
  const motivoDesfazer = c.pode_desfazer ? undefined : "O prazo de 24 horas para desfazer expirou";
  const lista = c.itens.filter((i) => !soDif || (i.situacao !== "bateu" && Number(i.ajuste || 0) !== 0));
  const aAjustar = c.itens.filter((i) => Number(i.ajuste || 0) !== 0 && i.contado !== "").length;
  const verCustos = can("relatorios.custos.ver");
  const sobra = c.itens.filter((i) => Number(i.valor || 0) > 0).reduce((t, i) => t + Number(i.valor), 0);
  const perda = c.itens.filter((i) => Number(i.valor || 0) < 0).reduce((t, i) => t + Number(i.valor), 0);

  const fechar = async (aprovando: boolean) => {
    const ok = await confirm(
      "Fechar a contagem?",
      `${aAjustar === 0 ? "Nenhum produto com divergência: o estoque não é alterado." : `${aAjustar} ${aAjustar === 1 ? "produto será ajustado" : "produtos serão ajustados"} no estoque${verCustos ? ` (sobra ${brl(sobra)}, perda ${brl(Math.abs(perda))})` : ""}.`}${aprovando ? ` Você aprova também a divergência significativa de ${c.pendentes_aprovacao} ${c.pendentes_aprovacao === 1 ? "produto" : "produtos"}.` : ""} As vendas posteriores à leitura são descontadas da divergência. É possível desfazer em até 24 h.`,
      "Fechar contagem",
    );
    if (ok) await fazer("fechar", () => api.call(api.client.POST("/contagens/{id}/fechar", { params: { path: { id } }, body: { aprovar_divergencias: aprovando } })), "Contagem fechada");
  };
  const desfazer = async () => {
    const ok = await confirm("Desfazer a contagem?", "Os ajustes são estornados: o saldo de cada produto retorna ao anterior à contagem, sem desfazer as vendas posteriores. O registro fica em Movimentações.", "Desfazer contagem", true);
    if (ok) await fazer("desfazer", () => api.call(api.client.POST("/contagens/{id}/desfazer", { params: { path: { id } } })), "Contagem desfeita");
  };
  const cancelar = async () => {
    const ok = await confirm("Cancelar a contagem?", "Nada é lançado no estoque e as leituras permanecem apenas como histórico.", "Cancelar contagem", true);
    if (ok) await fazer("cancelar", () => api.call(api.client.POST("/contagens/{id}/cancelar", { params: { path: { id } } })), "Contagem cancelada");
  };

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Estoque › Contagens</div>
          <h1>
            Contagem nº {c.numero} · {c.nome}
            <span className={`status ${STATUS[c.status]!.c} ct-st`} data-testid="contagem-status">{STATUS[c.status]!.l}</span>
          </h1>
        </div>
        <div className="actions">
          <Link to="/estoque/contagens" className="btn ghost"><ArrowLeft className="ic" />Contagens</Link>
          {aberta && can("estoque.contagens.contar") && <Link to="/campo/contagem" className="btn"><Barcode className="ic" />Contar</Link>}
          {aberta && can("estoque.contagens.gerir") && <button className="btn ghost" onClick={() => void cancelar()} disabled={!!ocupado} data-testid="contagem-cancelar">Cancelar</button>}
          {aberta && can("estoque.contagens.gerir") && (
            <>
              <button className="btn primary" onClick={() => void fechar(false)} disabled={!!ocupado || c.pendentes_aprovacao > 0 || c.itens.length === 0} title={motivoFechar} aria-describedby={motivoFechar ? "contagem-fechar-motivo" : undefined} data-testid="contagem-fechar">
                <CheckCircle className="ic" />Fechar contagem
              </button>
              {motivoFechar && <Motivo id="contagem-fechar-motivo">{motivoFechar}</Motivo>}
            </>
          )}
          {fechada && can("estoque.contagens.gerir") && (
            <>
              <button className="btn" onClick={() => void desfazer()} disabled={!c.pode_desfazer || !!ocupado} title={motivoDesfazer} aria-describedby={motivoDesfazer ? "contagem-desfazer-motivo" : undefined} data-testid="contagem-desfazer">
                <ClockCounterClockwise className="ic" />Desfazer
              </button>
              {motivoDesfazer && <Motivo id="contagem-desfazer-motivo">{motivoDesfazer}</Motivo>}
            </>
          )}
        </div>
      </div>
      <EstoqueTabs />

      <p className="muted ct-meta reveal">
        {c.loja_nome}{c.area ? ` · ${c.area}` : ""} · aberta em {dataHoraBR(c.iniciada_em)} por {c.criada_por || "—"}
        {c.fechada_em && <> · fechada em {dataHoraBR(c.fechada_em)} por {c.fechada_por || "—"}</>}
        {c.desfeita_em && <> · desfeita em {dataHoraBR(c.desfeita_em)} por {c.desfeita_por || "—"}</>}
        {fechada && c.desfazer_ate && c.pode_desfazer && <> · pode ser desfeita até {dataHoraBR(c.desfazer_ate)}</>}
      </p>

      {aberta && c.pendentes_aprovacao > 0 && (
        <div className="cp-aviso ct-aviso reveal" role="status" data-testid="contagem-pendentes">
          <b><Warning className="ic" /> {c.pendentes_aprovacao} {c.pendentes_aprovacao === 1 ? "produto tem" : "produtos têm"} divergência acima de {c.regra.limite_pct} % ou de {brl(c.regra.limite_valor)}</b>
          <span>O fechamento exige a aprovação do gerente. Confira, solicite nova contagem ou aprove.</span>
          {can("estoque.contagens.aprovar") && can("estoque.contagens.gerir") && (
            <div className="cp-aviso-ac"><button className="btn" onClick={() => void fechar(true)} disabled={!!ocupado} data-testid="contagem-aprovar-fechar"><ShieldCheck className="ic" />Aprovar tudo e fechar</button></div>
          )}
        </div>
      )}

      <RodadaCiclica sugeridos={c.sugeridos} />

      <div className="stats reveal ct-kpis">
        <div className="stat"><div className="l">Produtos contados</div><div className="v num">{c.produtos}</div></div>
        <div className="stat"><div className="l">Leituras · contadores</div><div className="v num">{c.leituras} · {c.contadores}</div></div>
        <div className="stat"><div className="l">Com divergência</div><div className="v num">{aberta ? c.itens.filter((i) => i.contado !== "" && Number(i.ajuste) !== 0).length : c.com_diferenca}</div></div>
        {verCustos && <div className="stat"><div className="l">Sobra · perda</div><div className="v num"><span className="pos-t">{brl(sobra)}</span> · <span className="neg-t">{brl(Math.abs(perda))}</span></div></div>}
      </div>

      <div className="toolbar reveal">
        <button className={`chip ${soDif ? "on" : ""}`} aria-pressed={soDif} onClick={() => setSoDif(!soDif)} data-testid="contagem-so-diferenca"><Funnel className="ic" />Apenas com divergência</button>
      </div>

      {c.itens.length === 0 ? (
        <div className="empty-state reveal" data-testid="contagem-sem-itens">
          <b>Nenhum item contado ainda</b>
          <p>{aberta ? "Os produtos aparecem aqui, com a divergência, assim que os contadores leem os códigos. A lista é atualizada automaticamente." : "Esta contagem não teve leituras."}</p>
        </div>
      ) : (
        <TabelaResponsiva rotulo={`Contagem nº ${c.numero} · ${c.nome}`}
          className="table-wrap reveal"
          colunas={[{ id: "p", label: "Produto", prioridade: 1, principal: true }, { id: "b", label: "Na leitura", prioridade: 2 }, { id: "v", label: "Vendido durante a contagem", prioridade: 2 }, { id: "c", label: "Contado", prioridade: 1 }, { id: "a", label: "Ajuste", prioridade: 1 }, { id: "r", label: "R$", prioridade: 2 }, { id: "s", label: "Situação", prioridade: 1 }, { id: "ac", label: "", prioridade: 1 }]}
        >
          <table data-testid="contagem-itens">
            <thead>
              <tr>
                <th>Produto</th>
                <th className="r">Na leitura</th>
                <th className="r">Vendido durante a contagem</th>
                <th className="r">Contado</th>
                <th className="r">Ajuste</th>
                <th className="r">R$</th>
                <th>Situação</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {lista.map((i) => (
                <tr key={i.item_id} data-testid="contagem-item">
                  <td>
                    <CelulaProduto foto={i.foto_id}>
                      <b>{nomeItem(i)}</b>
                      {i.localizacao && <small className="muted" data-testid="localizacao"> · {i.localizacao}</small>}
                      <small className="muted ct-cont"> {i.contadores.map((x) => `${x.nome}: ${qtd(x.quantidade)}`).join(" · ")}</small>
                      {i.recontagem && <small className="muted"> · recontagem solicitada</small>}
                    </CelulaProduto>
                  </td>
                  <td className="r num">{i.contado === "" ? "—" : qtd(i.saldo_bip)}</td>
                  <td className="r num">{i.contado === "" || Number(i.vendido_meio) === 0 ? "—" : qtd(i.vendido_meio)}</td>
                  <td className="r num">{i.contado === "" ? "—" : qtd(i.contado)}</td>
                  <td className={`r num ${classeSinal(i.ajuste)}`}>{i.contado === "" ? "—" : sinal(i.ajuste)}</td>
                  <td className={`r num ${classeSinal(i.valor)}`}>{reais(i.valor)}</td>
                  <td>
                    <span className={`status ${SITUACAO[i.situacao]!.c}`}>{i.contado === "" ? "Aguardando recontagem" : SITUACAO[i.situacao]!.l}</span>
                    {i.aprovado && i.aprovado_por && <small className="muted"> aprovado por {i.aprovado_por}</small>}
                  </td>
                  <td className="ct-ac">
                    {aberta && i.contado !== "" && can("estoque.contagens.gerir") && (
                      <button className="btn sm" disabled={!!ocupado} onClick={() => void fazer("recontar" + i.item_id, () => api.call(api.client.POST("/contagens/{id}/recontagem", { params: { path: { id } }, body: { item_ids: [i.item_id] } })), "Recontagem solicitada: o produto aparece na lista do contador")} data-testid="contagem-recontar">Recontar</button>
                    )}
                    {aberta && i.situacao === "aprovar" && can("estoque.contagens.aprovar") && (
                      <button className="btn sm primary" disabled={!!ocupado} onClick={() => void fazer("aprovar" + i.item_id, () => api.call(api.client.POST("/contagens/{id}/aprovar", { params: { path: { id } }, body: { item_id: i.item_id } })), "Divergência aprovada")} data-testid="contagem-aprovar">Aprovar</button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
      {c.itens.length > 0 && lista.length === 0 && <p className="muted reveal">Nenhum produto com divergência: todos conferem com o sistema.</p>}
      <p className="muted ct-rodape reveal">
        <X className="ic" style={{ display: "none" }} />
        Saldo na leitura = saldo do sistema no momento da leitura. Vendas e entradas posteriores são consideradas (ajuste = contado − saldo na leitura), portanto a venda não gera falta. Cada produto gera um movimento «Contagem» em Movimentações.
        {" "}<button className="link" onClick={() => void nav({ to: "/estoque/movimentacoes" })}>Ver movimentações</button>
      </p>
      {node}
    </>
  );
}
