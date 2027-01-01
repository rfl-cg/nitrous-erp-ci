import { CelulaProduto } from "../../ui/LinhaProduto";
import { msgErroLeitura } from "../../lib/erro";
import { RodapePaginacao } from "../../ui/Paginacao";
import { ArrowLeft, Barcode, CalendarBlank, CheckCircle, ClockCounterClockwise, DownloadSimple, Funnel, Plus, ShieldCheck, Warning, X } from "@phosphor-icons/react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { lazy } from "react";
import { useRegistrosPorPagina } from "../../lib/gerais";
import { brl, dataHoraBR } from "../../lib/format";
import { api, useCan, useMe } from "../../lib/session";
import { useEstadoDaTela, VistaPorModo } from "../../lib/estado-da-tela";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { CorpoDaLista } from "../../ui/CorpoDaLista";
import { AvisoAtualizar } from "../../ui/ErroCarregar";
import { Field, Modal, Motivo, Spinner, ThAcoes } from "../../ui/ui";
import { linhaClicavel } from "../../ui/linhaClicavel";
import { LinkLinha } from "../../ui/LinkLinha";
import { EstoqueTabs, periodoDoMes, PeriodoPicker, VazioPeriodo, type Periodo } from "./comum";
import { ContagemCiclicaPainel, RodadaCiclica } from "./ContagemCiclica";
import { classeSinal, nomeItem, reais, resumoDasContagens, sinal, SITUACAO_CONTAGEM, STATUS_CONTAGEM, useContagem, useExportarContagens, useNovaContagem } from "./contagensRegras";
import { qtd } from "../../lib/numeros";
import "./contagens.css";

// Estoque › Contagens (LX-08): a visão da gerência. Quem conta (no celular, Modo vendedor › Contagem de estoque) não vê o saldo; aqui aparece o saldo
// do sistema na hora do bip, o que se vendeu no meio, o contado e a diferença (em unidades e em R$ pelo custo), e se precisa da aprovação.

const ContagensCelular = lazy(() => import("./celular/ContagensCelular"));
const ContagemVerCelular = lazy(() => import("./celular/ContagemVerCelular"));

export function ContagensLista() {
  return <VistaPorModo celular={<ContagensCelular />} mesa={<ContagensListaDeMesa />} />;
}

function ContagensListaDeMesa() {
  const registrosPorPagina = useRegistrosPorPagina();
  const can = useCan();
  const me = useMe();
  const nav = useNavigate();
  const [periodo, setPeriodo] = useEstadoDaTela<Periodo>("contagens:periodo", periodoDoMes);
  const [page, setPage] = useEstadoDaTela("contagens:pagina", 1);
  const { abrir, setAbrir, nome, setNome, area, setArea, criar, salvando } = useNovaContagem();
  const loja = me.data?.loja_atual?.id;
  const filtros = { loja_id: loja, de: periodo.de || undefined, ate: periodo.ate || undefined };
  const q = useQuery({
    queryKey: ["contagens", loja, periodo.de, periodo.ate, page, registrosPorPagina],
    queryFn: () => api.call(api.client.GET("/contagens", { params: { query: { ...filtros, page, per_page: registrosPorPagina } } })),
    placeholderData: keepPreviousData,
    enabled: !!loja,
  });
  const itens = q.data?.items ?? [];
  const { fechadas, produtos, bateram, sobra, perda } = resumoDasContagens(itens);
  const verCustos = can("relatorios.custos.ver");
  const { exportar, exportando } = useExportarContagens(filtros);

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
                  <td><span className={`status ${STATUS_CONTAGEM[c.status]!.c}`}>{STATUS_CONTAGEM[c.status]!.l}</span></td>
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
  return <VistaPorModo celular={<ContagemVerCelular id={id} />} mesa={<ContagemVerDeMesa id={id} />} />;
}

function ContagemVerDeMesa({ id }: { id: string }) {
  const can = useCan();
  const nav = useNavigate();
  const { q, falhou, c, soDif, setSoDif, ocupado, lista, sobra, perda, comDivergencia, motivoFechar, motivoDesfazer, fechar, desfazer, cancelar, recontar, aprovar, confirmNode: node } = useContagem(id, false);

  if (q.isLoading) return <Spinner />;
  if (falhou || !c) return <div className="page-head"><h1>Contagem</h1><p className="muted">{msgErroLeitura(q.error, "Não encontramos esta contagem.")}</p></div>;

  const aberta = c.status === "aberta";
  const fechada = c.status === "fechada";
  const verCustos = can("relatorios.custos.ver");

  return (
    <>
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Estoque › Contagens</div>
          <h1>
            Contagem nº {c.numero} · {c.nome}
            <span className={`status ${STATUS_CONTAGEM[c.status]!.c} ct-st`} data-testid="contagem-status">{STATUS_CONTAGEM[c.status]!.l}</span>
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
        <div className="stat"><div className="l">Com divergência</div><div className="v num">{comDivergencia}</div></div>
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
                    <span className={`status ${SITUACAO_CONTAGEM[i.situacao]!.c}`}>{i.contado === "" ? "Aguardando recontagem" : SITUACAO_CONTAGEM[i.situacao]!.l}</span>
                    {i.aprovado && i.aprovado_por && <small className="muted"> aprovado por {i.aprovado_por}</small>}
                  </td>
                  <td className="ct-ac">
                    {aberta && i.contado !== "" && can("estoque.contagens.gerir") && (
                      <button className="btn sm" disabled={!!ocupado} onClick={() => void recontar(i.item_id)} data-testid="contagem-recontar">Recontar</button>
                    )}
                    {aberta && i.situacao === "aprovar" && can("estoque.contagens.aprovar") && (
                      <button className="btn sm primary" disabled={!!ocupado} onClick={() => void aprovar(i.item_id)} data-testid="contagem-aprovar">Aprovar</button>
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
