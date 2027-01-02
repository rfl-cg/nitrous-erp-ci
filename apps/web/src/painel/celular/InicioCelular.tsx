// Início do celular (CEL-03, desenho `docs/modulos/celular-erp/inicio.webp`): o dia de hoje por permissão, cada bloco
// abrindo a lista já filtrada. Os números vêm do mesmo pedido do Painel (`POST /painel/dados`, `painel/dados.ts`);
// o painel inteiro, com layouts, período e comparação, continua em `/painel`. Computador e tablet não baixam este pedaço.
import {
  ArrowsClockwise, CaretDown, CheckCircle, Package, Receipt, Robot, SealCheck, SquaresFour, Storefront, Truck, WarningCircle,
} from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy, Suspense, useMemo, useState } from "react";
import { brl } from "../../lib/format";
import { hojeISO } from "../../lib/datas";
import { contagem } from "../../lib/plural";
import { useRede } from "../../lib/offline/rede";
import { api, useCan, useMe } from "../../lib/session";
import { podeEntregar } from "../../shell/modo-campo";
import { ErroCarregar } from "../../ui/ErroCarregar";
import { Folha } from "../../ui/celular/Folha";
import { Linha } from "../../ui/celular/Linha";
import { Secao } from "../../ui/celular/Secao";
import { useDadosPainel } from "../dados";
import { ImplantacaoTopo } from "../Implantacao";
import { saudacao } from "../saudacao";
import type { DadosAgenda, DadosEstoque, DadosSerie, DadosVencer, DadoWidget, Filtros, ItemLayout, WidgetDef } from "../tipos";
import { alturas, comparacaoDoDia, resumoDeNomes, semanaDoInicio, valorEmLinhas, valorLongo, vendasDoDia } from "./inicio-regras";
import "../painel.css"; // o quadro de implantação é o mesmo do Painel
import "./inicio-celular.css";

const ComunicadosDestaque = lazy(() => import("../../pages/ComunicadosDestaque"));

// O pedido ao Painel só precisa do tipo de cada quadro (não busca o catálogo nem os layouts: menos idas na abertura).
const DEFS = new Map(
  ["vendas_tempo", "contas_vencer", "estoque_alerta", "agenda_hoje"].map((tipo) => [tipo, { tipo, opcoes: [] } as unknown as WidgetDef]),
);
const quadro = (uid: string, tipo: string, opcoes: Record<string, string> = {}): ItemLayout => ({ uid, tipo, tamanho: "M", opcoes });

/** A loja escolhida vale até sair do app, como os filtros do Painel: nada é gravado. */
const escolha = { usuario: "", loja: "" };

/** Acrescenta a loja ao endereço da lista (que já tem filtro); sem loja, a lista abre na loja da sessão. */
const comLoja = (href: string, loja: string) => (loja ? `${href}&loja=${loja}` : href);

const ir = (nav: ReturnType<typeof useNavigate>, href: string) => {
  const [to, qs] = href.split("?");
  void nav({ to, search: qs ? Object.fromEntries(new URLSearchParams(qs)) : undefined } as never);
};

function CartaoContas({ titulo, href, dado, testid, aoIr, aoTentar }: { titulo: string; href: string; dado: DadoWidget | undefined; testid: string; aoIr: (h: string) => void; aoTentar: () => void }) {
  const v = dado?.status === "ok" ? (dado.dados as DadosVencer) : undefined;
  const valor = v ? brl(v.soma) : "";
  return (
    <section className={`ic-card ic-contas ${valorLongo(valor) ? "ic-larga" : ""}`} data-testid={testid}>
      <a
        className="ic-estica"
        href={href}
        aria-label={titulo}
        onClick={(e) => {
          if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
          e.preventDefault();
          aoIr(href);
        }}
      />
      <h2 className="ic-rotulo">{titulo}</h2>
      {dado?.status === "erro" ? (
        <button type="button" className="btn ic-tentar" onClick={aoTentar}>Tentar novamente</button>
      ) : !v ? (
        <span className="ic-esqueleto" role="status" aria-label="Carregando"><span className="skeleton" /><span className="skeleton" /></span>
      ) : (
        <>
          <p className="ic-valor ic-medio" data-testid={`${testid}-valor`}>{valorEmLinhas(valor)}</p>
          <p className="ic-sub">{v.total ? contagem(v.total, "conta", "contas") : "Nenhuma conta"}</p>
        </>
      )}
    </section>
  );
}

export function InicioCelular() {
  const { data: me } = useMe();
  const can = useCan();
  const nav = useNavigate();
  const qc = useQueryClient();
  const online = useRede().online;
  const hoje = hojeISO();
  const lojas = me?.lojas ?? [];
  if (escolha.usuario !== (me?.user_id ?? "")) Object.assign(escolha, { usuario: me?.user_id ?? "", loja: "" });
  const [loja, setLoja] = useState(escolha.loja);
  const [escolhendo, setEscolhendo] = useState(false);
  const [atualizando, setAtualizando] = useState(false);
  const lojaAtiva = lojas.some((l) => l.id === loja) ? loja : "";
  const nomeLoja = lojaAtiva ? lojas.find((l) => l.id === lojaAtiva)!.nome : "Todas as lojas";

  const podeVendas = can("relatorios.vendas.ver") && can("vendas.vendas.ver");
  const soSuas = podeVendas && !can("vendas.comissoes.todos");
  const podeReceber = can("financeiro.receber.ver");
  const podePagar = can("financeiro.pagar.ver");
  const podeEstoque = can("relatorios.estoque.ver") && can("itens.produtos.ver");
  const podeAgenda = can("agenda.ver");
  const podeAprovar = can("alcada.aprovar");
  const podeAgentes = can("mcp.aprovacoes.ver|mcp.aprovar");
  const podeNotas = can("fiscal.notas.ver");

  // Cada lista abre na loja da sessão; o endereço leva a escolha do Início, para a lista somar o mesmo que o cartão.
  const variasLojas = lojas.length > 1;
  const outraLoja = lojaAtiva && lojaAtiva !== me?.loja_atual.id ? lojaAtiva : "";
  const todas = !lojaAtiva && variasLojas;
  // «Minhas vendas de hoje» soma só as do vendedor: a lista abre com o mesmo filtro (sem vínculo com funcionário, o cartão soma tudo)
  const meuVendedor = soSuas && me?.funcionario_id && !me.funcionario_id.startsWith("00000000-") ? me.funcionario_id : "";
  const lojaDoFinanceiro = todas ? "todas" : outraLoja;
  // a tela de notas e a de entregas só mostram a loja da sessão: com outra escolhida no Início, a linha não aparece
  const comNotas = podeNotas && !outraLoja;
  const comCargas = !!me && podeEntregar(me) && can("vendas.entregas.ver") && !outraLoja;

  const ids = lojas.map((l) => l.id).join(",");
  const filtros: Filtros = useMemo(
    () => ({ ...semanaDoInicio(hoje), comparar: "nenhum", lojas: lojaAtiva ? [lojaAtiva] : ids.split(",").filter(Boolean) }),
    [hoje, lojaAtiva, ids],
  );
  const itens = useMemo(
    () => [
      podeVendas && quadro("ic-vendas", "vendas_tempo", { agrupar: "dia", metrica: "faturamento" }),
      podeReceber && quadro("ic-receber", "contas_vencer", { lado: "receber", aba: "hoje" }),
      podePagar && quadro("ic-pagar", "contas_vencer", { lado: "pagar", aba: "hoje" }),
      podeReceber && quadro("ic-receber-venc", "contas_vencer", { lado: "receber", aba: "vencidas" }),
      podePagar && quadro("ic-pagar-venc", "contas_vencer", { lado: "pagar", aba: "vencidas" }),
      podeEstoque && quadro("ic-estoque", "estoque_alerta", { lista: "abaixo_minimo" }),
      podeAgenda && quadro("ic-agenda", "agenda_hoje"),
    ].filter((i): i is ItemLayout => !!i),
    [podeVendas, podeReceber, podePagar, podeEstoque, podeAgenda],
  );
  const painel = useDadosPainel(filtros, itens, DEFS, !!me);
  const dado = (uid: string) => painel.dados?.[uid];
  const ok = <T,>(uid: string): T | undefined => (dado(uid)?.status === "ok" ? (dado(uid)!.dados as T) : undefined);
  const prontos = !!painel.dados || painel.erro || itens.length === 0;
  const tentar = (uid: string) => () => void painel.tentarDeNovo(itens.find((i) => i.uid === uid));

  // As pendências que o Painel não tem saem das listas de sempre, depois dos números principais (não atrasam a abertura).
  const aprovacoes = useQuery({
    queryKey: ["inicio", "aprovacoes", me?.loja_atual.id],
    enabled: podeAprovar && prontos,
    queryFn: () => api.call(api.client.GET("/aprovacoes", { params: { query: { decido: true, per_page: 3 } } })),
  });
  // a mesma chave da contagem de «Aprovações de agentes»
  const agentes = useQuery({
    queryKey: ["mcp-aprovacoes", "pendentes-contagem"],
    enabled: podeAgentes && prontos,
    queryFn: () => api.call(api.client.GET("/aprovacoes-mcp", { params: { query: { estado: "pendente", per_page: 1 } } })) as Promise<{ pendentes: number }>,
  });
  const lojaDasNotas = me?.loja_atual.id;
  const nfe = useQuery({
    queryKey: ["inicio", "notas", 55, lojaDasNotas],
    enabled: comNotas && prontos,
    queryFn: () => api.call(api.client.GET("/fiscal/nfe", { params: { query: { situacao: "rejeitada", loja_id: lojaDasNotas, per_page: 1 } } })),
  });
  const nfce = useQuery({
    queryKey: ["inicio", "notas", 65, lojaDasNotas],
    enabled: comNotas && prontos,
    queryFn: () => api.call(api.client.GET("/fiscal/nfce", { params: { query: { situacao: "rejeitada", loja_id: lojaDasNotas, per_page: 1 } } })),
  });
  // só a contagem: a cópia das cargas no aparelho é do Modo vendedor e de «Entregas»
  const cargas = useQuery({
    queryKey: ["inicio", "cargas", me?.loja_atual.id],
    enabled: comCargas && prontos,
    queryFn: () => api.call(api.client.GET("/entregas", { params: { query: { minhas: true, ativas: true, per_page: 1 } } })),
  });
  const cargasAbertas = comCargas ? (cargas.data?.total ?? 0) : 0;

  const abrir = (href: string) => ({ href, aoTocar: () => ir(nav, href) });
  // como no desenho: a linha diz o que se faz ao tocar
  const acao = (texto: string) => ({ texto, tom: "info" as const });
  const atualizar = () => {
    setAtualizando(true);
    void Promise.allSettled([
      painel.atualizar(),
      ...[aprovacoes, agentes, nfe, nfce, cargas].filter((q) => q.isFetched).map((q) => q.refetch()),
      qc.invalidateQueries({ queryKey: ["painel", "implantacao"] }),
    ]).finally(() => setAtualizando(false));
  };

  const serie = ok<DadosSerie>("ic-vendas");
  const vendas = serie && vendasDoDia(serie.atual, hoje);
  const comparacao = vendas && comparacaoDoDia(vendas.total, vendas.anterior, hoje);
  const barras = vendas ? alturas(vendas.dias) : [];
  const vencidasReceber = ok<DadosVencer>("ic-receber-venc");
  const vencidasPagar = ok<DadosVencer>("ic-pagar-venc");
  const estoque = ok<DadosEstoque>("ic-estoque");
  const agenda = ok<DadosAgenda>("ic-agenda");
  // o servidor devolve só o que esta pessoa decide: as três primeiras e, em `total`, quantas são ao todo
  const paraAprovar = aprovacoes.data?.items ?? [];
  const totalParaAprovar = aprovacoes.data?.total ?? 0;

  const icone = (I: typeof Truck, tom: "perigo" | "aviso" | "info" = "info") => (
    <span className="ic-selo" data-tom={tom} aria-hidden="true"><I weight="regular" /></span>
  );
  const notas = [
    { q: nfe, rota: "/fiscal/nfe", um: "NF-e", varias: "NF-e rejeitadas" },
    { q: nfce, rota: "/fiscal/nfce", um: "NFC-e", varias: "NFC-e rejeitadas" },
  ].flatMap(({ q, rota, um, varias }) => {
    const total = comNotas ? (q.data?.total ?? 0) : 0;
    const ultima = q.data?.items?.[0];
    if (!total || !ultima) return [];
    return [
      <Linha
        key={rota}
        testid="inicio-nota"
        inicio={icone(WarningCircle, "perigo")}
        titulo={total === 1 ? `${um} ${ultima.numero} rejeitada` : `${total} ${varias}`}
        secundaria={[variasLojas ? me?.loja_atual.nome : "", total === 1 ? ultima.motivo : `Última: ${ultima.numero}. ${ultima.motivo}`].filter(Boolean).join(" · ")}
        situacao={acao("Corrigir")}
        {...abrir(`${rota}?situacao=rejeitada`)}
      />,
    ];
  });
  const linhas = [
    ...notas,
    ...paraAprovar.map((a) => (
      <Linha
        key={a.id}
        testid="inicio-aprovacao"
        inicio={icone(SealCheck)}
        titulo={`Aprovação de ${a.tipo === "exportacao" ? "exportação" : a.tipo}`}
        secundaria={[a.alvo_descricao, a.valor_oculto ? "" : brl(a.valor)].filter(Boolean).join(" · ")}
        situacao={acao("Analisar")}
        {...abrir(a.rota)}
      />
    )),
    totalParaAprovar > paraAprovar.length && (
      <Linha key="mais-aprovacoes" testid="inicio-mais-aprovacoes" inicio={icone(SealCheck)} titulo={`Mais ${contagem(totalParaAprovar - paraAprovar.length, "aprovação", "aprovações")}`} seta {...abrir("/configuracoes/aprovacoes-mcp")} />
    ),
    !!agentes.data?.pendentes && (
      <Linha
        key="agentes"
        testid="inicio-agentes"
        inicio={icone(Robot)}
        titulo={contagem(agentes.data.pendentes, "pedido de agente de IA", "pedidos de agentes de IA")}
        secundaria="Aguardando aprovação"
        situacao={acao("Analisar")}
        {...abrir("/configuracoes/aprovacoes-mcp")}
      />
    ),
    !!vencidasReceber?.total && (
      <Linha
        key="receber"
        testid="inicio-receber-vencidas"
        inicio={icone(Receipt, "aviso")}
        titulo={contagem(vencidasReceber.total, "conta a receber vencida", "contas a receber vencidas")}
        secundaria={brl(vencidasReceber.soma)}
        situacao={acao("Cobrar")}
        {...abrir(comLoja("/financeiro/contas-a-receber?status=atrasado", lojaDoFinanceiro))}
      />
    ),
    !!vencidasPagar?.total && (
      <Linha
        key="pagar"
        testid="inicio-pagar-vencidas"
        inicio={icone(Receipt, "perigo")}
        titulo={contagem(vencidasPagar.total, "conta a pagar vencida", "contas a pagar vencidas")}
        secundaria={brl(vencidasPagar.soma)}
        situacao={acao("Pagar")}
        {...abrir(comLoja("/financeiro/contas-a-pagar?status=atrasado", lojaDoFinanceiro))}
      />
    ),
    !!estoque?.total && (
      <Linha
        key="estoque"
        testid="inicio-estoque"
        inicio={icone(Package, "aviso")}
        titulo={contagem(estoque.total, "item com estoque abaixo do mínimo", "itens com estoque abaixo do mínimo")}
        secundaria={resumoDeNomes(estoque.itens.map((i) => i.nome), estoque.total)}
        situacao={acao("Ver itens")}
        {...abrir(comLoja("/itens/produtos?situacao_estoque=abaixo_minimo&ativo=true", variasLojas ? lojaAtiva || "todas" : ""))}
      />
    ),
    cargasAbertas > 0 && (
      <Linha key="cargas" testid="inicio-entregas" inicio={icone(Truck)} titulo={contagem(cargasAbertas, "carga de entrega em aberto", "cargas de entrega em aberto")} seta {...abrir("/campo/entregas")} />
    ),
  ].filter(Boolean);

  const comPendencias = podeReceber || podePagar || podeEstoque || comNotas || podeAprovar || podeAgentes || comCargas;
  const uidsPendencias = new Set(["ic-receber-venc", "ic-pagar-venc", "ic-estoque"]);
  const falhas = itens.filter((i) => uidsPendencias.has(i.uid) && dado(i.uid)?.status === "erro");
  const painelFalhou = painel.erro && !painel.dados;
  // «isPending», não «isLoading»: a consulta parada por falta de conexão ainda não respondeu, e a tela não pode dizer «Nenhuma pendência.»
  const consultadas = [podeAprovar && aprovacoes, podeAgentes && agentes, comNotas && nfe, comNotas && nfce, comCargas && cargas].filter((q) => !!q);
  const carregandoPendencias = !prontos || consultadas.some((q) => q.isPending);
  // o erro de cada consulta por nome: é o que a guarda `check-erro-listas` confere
  const erroListas = aprovacoes.isError ? aprovacoes : agentes.isError ? agentes : comNotas && nfe.isError ? nfe : comNotas && nfce.isError ? nfce : comCargas && cargas.isError ? cargas : undefined;

  return (
    <div className="cel inicio-cel" data-testid="inicio-celular">
      <div className="ic-alto">
        <h1>{me?.nome ? `${saudacao()}, ${me.nome.split(" ")[0]}` : saudacao()}</h1>
        <div className="ic-acoes">
          {lojas.length > 1 && (
            <button type="button" className="ic-lojas" aria-haspopup="dialog" onClick={() => setEscolhendo(true)} data-testid="inicio-lojas">
              <Storefront aria-hidden="true" /><span>{nomeLoja}</span><CaretDown aria-hidden="true" />
            </button>
          )}
          <button type="button" className={`cel-topo-bt ic-atualizar ${painel.carregando || atualizando ? "gira" : ""}`} aria-label="Atualizar os dados" onClick={atualizar} data-testid="inicio-atualizar">
            <ArrowsClockwise aria-hidden="true" />
          </button>
        </div>
      </div>
      {!online && <p className="ic-aviso" role="status" data-testid="inicio-sem-conexao">Sem conexão. Os números são atualizados após a reconexão.</p>}

      <Suspense fallback={null}>
        <ComunicadosDestaque />
      </Suspense>
      <ImplantacaoTopo />

      {painel.erro && !painel.dados && <ErroCarregar q={{ error: null, refetch: painel.atualizar }} oque="os números de hoje" />}

      {podeVendas && dado("ic-vendas")?.status !== "proibido" && !(painel.erro && !painel.dados) && (
        <section className="ic-card ic-vendas" data-testid="inicio-vendas">
          <Link
            className="ic-estica"
            to="/vendas"
            search={{ de: hoje, ate: hoje, ...(todas ? { loja: "todas" } : outraLoja ? { loja: outraLoja } : {}), ...(meuVendedor ? { vendedor: meuVendedor } : {}) } as never}
            aria-label={`${soSuas ? "Minhas vendas de hoje" : "Vendas de hoje"}${todas ? " de todas as lojas" : ""}`}
          />
          <h2 className="ic-rotulo">{soSuas ? "Minhas vendas de hoje" : "Vendas de hoje"}</h2>
          {dado("ic-vendas")?.status === "erro" ? (
            <button type="button" className="btn ic-tentar" onClick={tentar("ic-vendas")}>Tentar novamente</button>
          ) : !vendas || !comparacao ? (
            <span className="ic-esqueleto" role="status" aria-label="Carregando"><span className="skeleton" /><span className="skeleton" /></span>
          ) : (
            <>
              <p className={`ic-valor ${valorLongo(brl(vendas.total)) ? "ic-longo" : ""}`} data-testid="inicio-vendas-valor">{valorEmLinhas(brl(vendas.total))}</p>
              <p className="ic-delta" data-tom={comparacao.tom}>{comparacao.texto}</p>
              <div className="ic-barras" aria-hidden="true">
                {vendas.dias.map((d, i) => (
                  <span key={d.dia} className={d.hoje ? "hoje" : ""}>
                    <b><i style={{ height: `${barras[i]}%` }} /></b>
                    <small>{d.rotulo}</small>
                  </span>
                ))}
              </div>
              <p className="sr-only">Vendas dos últimos 7 dias: {vendas.dias.map((d) => `${d.rotulo} ${brl(d.valor)}`).join(", ")}</p>
            </>
          )}
        </section>
      )}

      {(podeReceber || podePagar) && !(painel.erro && !painel.dados) && (
        <div className="ic-par">
          {podeReceber && dado("ic-receber")?.status !== "proibido" && (
            <CartaoContas titulo="A receber hoje" href={comLoja("/financeiro/contas-a-receber?status=vencem_hoje", lojaDoFinanceiro)} dado={dado("ic-receber")} testid="inicio-receber" aoIr={(h) => ir(nav, h)} aoTentar={tentar("ic-receber")} />
          )}
          {podePagar && dado("ic-pagar")?.status !== "proibido" && (
            <CartaoContas titulo="A pagar hoje" href={comLoja("/financeiro/contas-a-pagar?status=vencem_hoje", lojaDoFinanceiro)} dado={dado("ic-pagar")} testid="inicio-pagar" aoIr={(h) => ir(nav, h)} aoTentar={tentar("ic-pagar")} />
          )}
        </div>
      )}

      {comPendencias && (
        <Secao titulo="Pendências" acao={podeAprovar || podeAgentes ? { rotulo: "Ver aprovações", aoTocar: () => ir(nav, "/configuracoes/aprovacoes-mcp") } : undefined}>
          {linhas.length > 0 && <ul className="cel-cartao" data-testid="inicio-pendencias">{linhas}</ul>}
          {falhas.length > 0 && (
            <button type="button" className="btn ic-tentar" onClick={() => void painel.tentarDeNovo(falhas[0])}>Tentar novamente</button>
          )}
          {erroListas && <ErroCarregar q={erroListas} oque="parte das pendências" compacto />}
          {carregandoPendencias && !painelFalhou && linhas.length === 0 && <span className="ic-esqueleto ic-card" role="status" aria-label="Carregando"><span className="skeleton" /><span className="skeleton" /></span>}
          {!carregandoPendencias && !painelFalhou && !erroListas && falhas.length === 0 && linhas.length === 0 && (
            <p className="ic-vazio" data-testid="inicio-sem-pendencias"><CheckCircle aria-hidden="true" />Nenhuma pendência.</p>
          )}
        </Secao>
      )}

      {podeAgenda && dado("ic-agenda")?.status !== "proibido" && (agenda || dado("ic-agenda")?.status === "erro") && (
        <Secao titulo="Compromissos de hoje" acao={{ rotulo: "Ver agenda", aoTocar: () => ir(nav, "/agenda") }}>
          {dado("ic-agenda")?.status === "erro" ? (
            <button type="button" className="btn ic-tentar" onClick={tentar("ic-agenda")}>Tentar novamente</button>
          ) : agenda!.itens.length === 0 ? (
            <p className="ic-vazio">Nenhum compromisso para hoje.</p>
          ) : (
            <ul className="cel-cartao" data-testid="inicio-agenda">
              {agenda!.itens.slice(0, 3).map((i, n) => <Linha key={n} titulo={i.titulo} secundaria={i.sub || undefined} valor={i.hora || undefined} {...abrir("/agenda")} />)}
            </ul>
          )}
        </Secao>
      )}

      <ul className="cel-cartao">
        <Linha testid="inicio-painel" inicio={icone(SquaresFour)} titulo="Abrir o painel completo" secundaria="Indicadores, períodos, comparação e layouts" seta {...abrir("/painel")} />
      </ul>

      <Folha aberta={escolhendo} titulo="Lojas" onFechar={() => setEscolhendo(false)}>
        <ul className="cel-cartao">
          {[{ id: "", nome: "Todas as lojas" }, ...lojas].map((l) => (
            <Linha
              key={l.id}
              titulo={l.nome}
              situacao={l.id === lojaAtiva ? { texto: "Selecionada", tom: "info" } : undefined}
              aoTocar={() => {
                escolha.loja = l.id;
                setLoja(l.id);
                setEscolhendo(false);
              }}
            />
          ))}
        </ul>
      </Folha>
    </div>
  );
}
