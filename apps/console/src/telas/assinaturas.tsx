import { useState } from "react";
import { get, post } from "../api";
import { data, dataHora, mesAno, num, pct } from "../format";
import { Camada, Card, Chip, Estado, Grafico, Icone, Kpi, Vazio, useCarga, useDebounce, useToast, type Tom } from "../ui";
import { DialogoCobranca, dinheiro, type AcaoCobranca } from "./assinaturas-dialogos";
import type { Assinatura, EstadoDaCobranca, Fatura, MensalidadeLinha, MensalidadesPagina, Receita } from "./assinaturas.tipos";
import "./assinaturas.css";

// CD-32 e CD-10: mensalidades das empresas, receita e régua de cobrança. Só o dono chega aqui (a API responde 404 aos demais).

const SITUACAO: Record<string, { rotulo: string; tom: Tom }> = {
  a_enviar: { rotulo: "Em preparação", tom: "info" }, aberta: { rotulo: "Em aberto", tom: "info" }, paga: { rotulo: "Paga", tom: "ok" },
  vencida: { rotulo: "Vencida", tom: "bad" }, cancelada: { rotulo: "Cancelada", tom: "" }, estornada: { rotulo: "Estornada", tom: "warn" },
  isenta: { rotulo: "Isenta", tom: "" }, contestada: { rotulo: "Contestada", tom: "bad" },
};
const FORMA: Record<string, string> = { PIX: "Pix", BOLETO: "Boleto", CREDIT_CARD: "Cartão", UNDEFINED: "A escolher" };
const EM_ABERTO = ["a_enviar", "aberta", "vencida"];
const CICLO = { mensal: "Mensal", anual: "Anual" };
const FILTROS = [["", "Todas"], ["atraso", "Em atraso"], ["a_vencer", "A vencer"]] as const;

// data sem hora («AAAA-MM-DD»): o meio-dia evita que o fuso mude o dia
const dia = (ymd?: string) => (ymd ? data(`${ymd}T12:00:00-03:00`) : "—");
const mesCurto = (m: string) => m.slice(5, 7) + "/" + m.slice(2, 4);

function chipDaLinha(l: MensalidadeLinha) {
  if (l.dias_atraso) return <Chip tom="bad">Em atraso há {num(l.dias_atraso)} {l.dias_atraso === 1 ? "dia" : "dias"}</Chip>;
  if (l.assinatura === "cancelada") return <Chip>Assinatura cancelada</Chip>;
  const s = l.estado ? SITUACAO[l.estado] : undefined;
  return s ? <Chip tom={s.tom}>{s.rotulo}</Chip> : <Chip tom="info">Aguardando pagamento</Chip>;
}

export function AssinaturasTela() {
  const receita = useCarga(() => get<Receita>("/plataforma/receita"), [], 300_000);
  const estado = useCarga(() => get<EstadoDaCobranca>("/plataforma/cobranca/estado"), [], 300_000);
  const [filtro, setFiltro] = useState("");
  const [q, setQ] = useState("");
  const busca = useDebounce(q, 300);
  const [pagina, setPagina] = useState(1);
  const lista = useCarga(() => {
    const p = new URLSearchParams({ page: String(pagina), per_page: "25" });
    if (filtro) p.set("filtro", filtro);
    if (busca.trim()) p.set("q", busca.trim());
    return get<MensalidadesPagina>("/plataforma/assinaturas?" + p);
  }, [filtro, busca, pagina]);
  const [aberta, setAberta] = useState<string>();
  const [acao, setAcao] = useState<AcaoCobranca | null>(null);
  const [versao, setVersao] = useState(0);
  const ligada = !!estado.dados && estado.dados.estado.modo !== "desligada";
  const feito = () => {
    receita.recarregar();
    estado.recarregar();
    lista.recarregar();
    setVersao((v) => v + 1);
  };

  return (
    <section className="scr" aria-labelledby="h-assinaturas">
      <div className="page-head">
        <div>
          <div className="eyebrow">Mensalidades por Pix, boleto e cartão</div>
          <h1 id="h-assinaturas">Assinaturas e pagamentos</h1>
        </div>
        {ligada ? <div className="actions"><button className="btn primary" onClick={() => setAcao({ tipo: "avulsa" })}>Nova cobrança</button></div> : null}
      </div>

      <Estado c={estado} linhas={1}>{(e) => <Faixa e={e} />}</Estado>
      <Estado c={receita} linhas={5}>{(r) => (r.tem_dados ? <Numeros r={r} /> : (
        <div className="grid"><div className="s12"><Vazio titulo="Nenhuma assinatura criada" texto="Os valores de receita, atraso e cancelamento aparecem quando a primeira empresa assinar um plano." /></div></div>
      ))}</Estado>

      <div className="grid ass-duas">
        <Card classe="s8" titulo="Mensalidades" plano>
          <div className="toolbar">
            <div className="seg" role="group" aria-label="Filtrar mensalidades">
              {FILTROS.map(([v, r]) => <button key={v} type="button" aria-pressed={filtro === v} onClick={() => { setFiltro(v); setPagina(1); }}>{r}</button>)}
            </div>
            <input className="in" type="search" aria-label="Buscar empresa" placeholder="Buscar empresa" value={q} onChange={(e) => { setQ(e.target.value); setPagina(1); }} />
          </div>
          <Estado c={lista} linhas={5}>{(p) => (p.items.length === 0 ? (
            <div className="ass-vazio">
              <Vazio titulo="Nenhuma mensalidade encontrada" texto={filtro || busca ? "Altere o filtro ou a busca." : "As mensalidades aparecem quando uma empresa assina um plano."} />
            </div>
          ) : (
            <>
              <div className="tw stack">
                <table className="tbl-cards ass-tabela">
                  <thead><tr><th>Empresa</th><th>Vencimento</th><th>Forma</th><th className="r">Valor</th><th>Situação</th><th aria-label="Ações" /></tr></thead>
                  <tbody>
                    {p.items.map((l) => (
                      <tr key={l.empresa_id}>
                        <td><b>{l.empresa}</b><div className="muted">{l.plano_nome} · {CICLO[l.ciclo]}</div></td>
                        <td data-l="Vencimento" className="num">{dia(l.vencimento)}</td>
                        <td data-l="Forma">{l.forma ? FORMA[l.forma] ?? l.forma : "—"}</td>
                        <td data-l="Valor" className="r num">{dinheiro(l.valor)}</td>
                        <td data-l="Situação">
                          <div className="ass-chips">
                            {chipDaLinha(l)}
                            {l.somente_consulta ? <Chip tom="warn">Somente consulta</Chip> : null}
                            {l.divergencia ? <Chip tom="warn">Diverge do provedor</Chip> : null}
                          </div>
                        </td>
                        <td className="r">
                          <div className="ass-botoes">
                            {ligada && l.fatura_id && l.estado && EM_ABERTO.includes(l.estado) ? (
                              <button type="button" className="btn sm" aria-label={`${l.dias_atraso ? "Cobrar agora" : "Reenviar cobrança"}: ${l.empresa}`}
                                onClick={() => setAcao({ tipo: "reenviar", empresa: l.empresa, fatura: { id: l.fatura_id!, valor: l.valor ?? "", estornado: "0" } })}>
                                {l.dias_atraso ? "Cobrar agora" : "Reenviar cobrança"}
                              </button>
                            ) : null}
                            <button type="button" className="btn sm" aria-label={`Abrir assinatura: ${l.empresa}`} onClick={() => setAberta(l.empresa_id)}>Abrir</button>
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              {p.total > p.per_page ? (
                <div className="pager">
                  <span className="grow num">Página {p.page} de {Math.ceil(p.total / p.per_page)}</span>
                  <button type="button" className="btn sm" disabled={p.page <= 1} onClick={() => setPagina(p.page - 1)}>Anterior</button>
                  <button type="button" className="btn sm" disabled={p.page * p.per_page >= p.total} onClick={() => setPagina(p.page + 1)}>Próxima</button>
                </div>
              ) : null}
            </>
          ))}</Estado>
        </Card>
        <Card classe="s4" titulo="Régua de cobrança"
          acao={estado.dados ? <button type="button" className="btn sm" onClick={() => setAcao({ tipo: "regua", regua: estado.dados!.regua })}>Alterar</button> : undefined}>
          <Estado c={estado} linhas={4}>{({ regua }) => (
            <ol className="tl">
              <li><b>{regua.aviso_antes_dias} {regua.aviso_antes_dias === 1 ? "dia" : "dias"} antes do vencimento</b><small>Aviso à empresa</small></li>
              <li><b>No vencimento</b><small>Aviso à empresa</small></li>
              <li><b>{regua.aviso_depois_dias} {regua.aviso_depois_dias === 1 ? "dia" : "dias"} após o vencimento</b><small>Novo aviso</small></li>
              <li className="todo"><b>{regua.restringir_dias} dias após o vencimento</b><small>Acesso somente para consulta</small></li>
              <li><b>Após o pagamento</b><small>Reativação automática do acesso</small></li>
            </ol>
          )}</Estado>
        </Card>
      </div>

      <Ficha key={aberta ?? ""} empresa={aberta} versao={versao} ligada={ligada} fechar={() => setAberta(undefined)} agir={setAcao} />
      {acao ? <DialogoCobranca acao={acao} fechar={() => setAcao(null)} feito={feito} /> : null}
    </section>
  );
}

function Faixa({ e }: { e: EstadoDaCobranca }) {
  const x = e.estado;
  const [titulo, texto, tom]: [string, string, Tom] = x.modo === "desligada"
    ? ["Cobrança desligada", "Nenhuma empresa é cobrada, avisada ou restringida." + (x.variaveis_faltam.length ? ` Configuração pendente no servidor: ${x.variaveis_faltam.join(", ")}.` : ""), "warn"]
    : x.modo === "sandbox"
      ? ["Ambiente de testes", x.simulada ? "O provedor de pagamento é simulado. Nenhum valor é movimentado." : "As cobranças são feitas no ambiente de testes do provedor. Nenhum valor é movimentado.", "info"]
      : ["Cobrança ativada", "As faturas são emitidas no provedor de pagamento e movimentam valores reais.", "ok"];
  const problemas = [
    x.eventos_com_erro ? `Avisos do provedor com erro: ${num(x.eventos_com_erro)}.` : "",
    x.divergencias ? `Faturas divergentes do provedor: ${num(x.divergencias)}. Abra a assinatura e use «Conferir no provedor».` : "",
  ].filter(Boolean);
  return (
    <div className="card ass-faixa" data-testid="estado-cobranca">
      <Chip tom={tom}>{titulo}</Chip>
      <p>{texto}{x.ultimo_aviso_em ? ` Último aviso do provedor: ${dataHora(x.ultimo_aviso_em)}.` : ""}</p>
      {problemas.length ? <p className="ass-alerta"><Icone nome="alert" tam={16} />{problemas.join(" ")}</p> : null}
    </div>
  );
}

function Numeros({ r }: { r: Receita }) {
  const variacao = r.recorrente && r.recorrente_mes_anterior ? Number(r.recorrente) - Number(r.recorrente_mes_anterior) : undefined;
  const rotulos = r.serie.map((s) => mesCurto(s.mes));
  return (
    <>
      <div className="grid kpis">
        <Kpi rotulo="Receita mensal recorrente" valor={dinheiro(r.recorrente)}
          sub={r.recorrente ? <>Valor médio de {dinheiro(r.valor_medio)} em {num(r.pagantes)} {r.pagantes === 1 ? "assinatura" : "assinaturas"}{variacao !== undefined ? ` · ${variacao >= 0 ? "+" : "−"}${dinheiro(Math.abs(variacao).toFixed(2))} em relação ao mês anterior` : ""}</> : "Nenhuma assinatura paga"} />
        <Kpi rotulo="Recebido no mês" valor={dinheiro(r.recebido_mes)} sub={r.mensalidades ? `${num(r.mensalidades_pagas)} de ${num(r.mensalidades)} mensalidades pagas` : "Nenhuma mensalidade neste mês"} />
        <Kpi rotulo="Valores em atraso" valor={dinheiro(r.em_atraso)} sub={r.empresas_em_atraso ? `${num(r.empresas_em_atraso)} ${r.empresas_em_atraso === 1 ? "empresa" : "empresas"}` : "Nenhuma fatura vencida"} />
        <Kpi rotulo="Cancelamentos no mês" valor={num(r.cancelamentos)} sub={r.cancelamento_pct !== undefined ? `${pct(r.cancelamento_pct, 1)} das assinaturas do início do mês` : "Sem base de comparação"} />
      </div>
      {r.serie.length ? (
        <div className="grid ass-duas">
          <Card classe="s8" titulo="Receita mensal recorrente" sub="últimos 8 meses">
            <div className="legend"><span><i style={{ background: "var(--c1)" }} />Clientes existentes</span><span><i style={{ background: "var(--c4)" }} />Novos clientes</span></div>
            <Grafico tipo="stack" rotulos={rotulos} series={[
              { nome: "Clientes existentes", cor: "--c1", v: r.serie.map((s) => Number(s.existentes)) },
              { nome: "Novos clientes", cor: "--c4", v: r.serie.map((s) => Number(s.novos)) },
            ]} />
            <details className="ass-dados">
              <summary>Ver os valores em tabela</summary>
              <div className="tw">
                <table>
                  <thead><tr><th>Mês</th><th className="r">Clientes existentes</th><th className="r">Novos clientes</th></tr></thead>
                  <tbody>
                    {r.serie.map((s) => <tr key={s.mes}><td>{mesCurto(s.mes)}</td><td className="r num">{dinheiro(s.existentes)}</td><td className="r num">{dinheiro(s.novos)}</td></tr>)}
                  </tbody>
                </table>
              </div>
            </details>
          </Card>
          <Card classe="s4" titulo="Previsão de receita" sub="estimativa">
            {r.previsao.length ? (
              <>
                <dl className="kv">{r.previsao.map((p) => <div key={p.mes} style={{ display: "contents" }}><dt>{mesAno(p.mes)}</dt><dd>{dinheiro(p.valor)}</dd></div>)}</dl>
                <p className="hint">Estimativa: receita recorrente de hoje, menos os cancelamentos já agendados.</p>
              </>
            ) : <p className="note">Não há assinatura paga para estimar.</p>}
          </Card>
        </div>
      ) : null}
    </>
  );
}

function Ficha({ empresa, versao, ligada, fechar, agir }: { empresa?: string; versao: number; ligada: boolean; fechar: () => void; agir: (a: AcaoCobranca) => void }) {
  const c = useCarga(() => (empresa ? get<Assinatura>(`/plataforma/assinaturas/${empresa}`) : Promise.resolve(undefined as never)), [empresa, versao]);
  const a = c.dados;
  return (
    <Camada aberta={!!empresa} fechar={fechar} tipo="drawer" rotuloId="ass-t">
      <div className="dr-h">
        <div style={{ flex: 1, minWidth: 0 }}>
          <div className="eyebrow">Assinatura</div>
          <h2 id="ass-t" className="ass-nome">{a?.linha.empresa ?? "Assinatura da empresa"}</h2>
          {a ? <div className="ass-chips">{chipDaLinha(a.linha)}<Chip>{a.linha.plano_nome} · {CICLO[a.linha.ciclo]}</Chip>{a.isenta ? <Chip tom="info">Isenta de cobrança</Chip> : null}</div> : null}
        </div>
        <button className="icon-btn" data-cancelar onClick={fechar} aria-label="Fechar" data-foco><Icone nome="x" /></button>
      </div>
      <div className="dr-b">
        <Estado c={c} linhas={6}>{(a) => <CorpoFicha a={a} ligada={ligada} agir={agir} />}</Estado>
      </div>
    </Camada>
  );
}

function CorpoFicha({ a, ligada, agir }: { a: Assinatura; ligada: boolean; agir: (x: AcaoCobranca) => void }) {
  const desconto = a.desconto_percentual ? `${a.desconto_percentual.replace(".", ",")}%` : a.desconto_valor ? dinheiro(a.desconto_valor) : "";
  return (
    <>
      {a.linha.cancela_no_fim ? <p className="note">Cancelamento agendado para o fim do período.{a.cancelamento_motivo ? ` Motivo informado: ${a.cancelamento_motivo}` : ""}</p> : null}
      <div>
        <h3>Valores e datas</h3>
        <dl className="kv">
          <dt>Valor contratado por ciclo</dt><dd>{dinheiro(a.valor)}</dd>
          {a.adicionais.map((x) => <div key={x.servico} style={{ display: "contents" }}><dt>Adicional incluído: {x.nome}</dt><dd>{dinheiro(x.valor)}</dd></div>)}
          <dt>Próxima fatura</dt><dd>{dinheiro(a.valor_proximo)}</dd>
          <dt>Próximo vencimento</dt><dd>{dia(a.proximo_vencimento)}</dd>
          <dt>Pago até</dt><dd>{dia(a.pago_ate)}</dd>
          {desconto ? <><dt>Desconto</dt><dd>{desconto}{a.desconto_ate ? ` até ${dia(a.desconto_ate)}` : ""}</dd></> : null}
        </dl>
      </div>
      <div>
        <h3>Ações da assinatura</h3>
        <div className="dr-act">
          {ligada ? (
            <>
              <button type="button" className="btn" onClick={() => agir({ tipo: "avulsa", empresa: { id: a.linha.empresa_id, nome: a.linha.empresa } })}>Nova cobrança</button>
              <button type="button" className="btn" onClick={() => agir({ tipo: "desconto", a })}>Aplicar desconto</button>
              <button type="button" className="btn" onClick={() => agir({ tipo: "conferir", a })}>Conferir no provedor</button>
            </>
          ) : null}
          <button type="button" className="btn" onClick={() => agir({ tipo: "cortesia", a })}>Conceder cortesia</button>
          <button type="button" className="btn" onClick={() => agir({ tipo: "plano", a })}>Alterar plano</button>
        </div>
        {ligada ? null : <p className="hint">Com a cobrança desligada, cobranças, descontos, estornos e conferência ficam indisponíveis.</p>}
      </div>
      <div>
        <h3>Faturas</h3>
        {a.faturas.length === 0 ? <p className="note">Nenhuma fatura emitida.</p> : (
          <ul className="ass-faturas">
            {a.faturas.map((f) => <FaturaItem key={f.id} f={f} empresa={a.linha.empresa} ligada={ligada} agir={agir} />)}
          </ul>
        )}
      </div>
    </>
  );
}

function FaturaItem({ f, empresa, ligada, agir }: { f: Fatura; empresa: string; ligada: boolean; agir: (x: AcaoCobranca) => void }) {
  const toast = useToast();
  const [emitindo, setEmitindo] = useState(false);
  const s = SITUACAO[f.estado];
  const aberta = EM_ABERTO.includes(f.estado);
  const estornavel = f.estado === "paga" && Number(f.estornado) < Number(f.valor);
  const nome = `${f.descricao}, vencimento ${dia(f.vencimento)}`;
  // CD-33: a nota é emitida pela empresa emissora do dono
  const emitirNota = async () => {
    setEmitindo(true);
    try {
      await post(`/plataforma/faturas/${f.id}/nota`);
      toast("Nota fiscal solicitada.");
    } catch {
      toast("Não foi possível solicitar a nota fiscal.");
    } finally {
      setEmitindo(false);
    }
  };
  return (
    <li>
      <div className="ass-fatura-topo">
        <b>{f.descricao}</b>
        <span className="num">{dinheiro(f.valor)}</span>
      </div>
      <div className="ass-chips">
        <Chip tom={s.tom}>{s.rotulo}</Chip>
        <span className="muted num">Vencimento {dia(f.vencimento)}</span>
        {Number(f.estornado) > 0 ? <span className="muted num">Estornado {dinheiro(f.estornado)}</span> : null}
        {f.nota_situacao ? <span className="muted">Nota fiscal {{ pendente: "pendente", rascunho: "em rascunho", emitida: "emitida", erro: "com erro" }[f.nota_situacao]}</span> : null}
      </div>
      {f.divergencia ? <p className="ass-alerta"><Icone nome="alert" tam={16} />{f.divergencia}</p> : null}
      <div className="ass-botoes">
        {f.link ? <a className="btn sm" href={f.link} target="_blank" rel="noreferrer noopener" aria-label={`Abrir fatura no provedor: ${nome}`}>Abrir fatura</a> : null}
        {ligada && aberta ? <button type="button" className="btn sm" aria-label={`Reenviar cobrança: ${nome}`} onClick={() => agir({ tipo: "reenviar", empresa, fatura: f })}>Reenviar cobrança</button> : null}
        {ligada && aberta ? <button type="button" className="btn sm danger" aria-label={`Cancelar fatura: ${nome}`} onClick={() => agir({ tipo: "cancelar", empresa, fatura: f })}>Cancelar fatura</button> : null}
        {ligada && estornavel ? <button type="button" className="btn sm" aria-label={`Estornar pagamento: ${nome}`} onClick={() => agir({ tipo: "estornar", empresa, fatura: f })}>Estornar pagamento</button> : null}
        {f.estado === "paga" && !f.nota_id ? <button type="button" className="btn sm" disabled={emitindo} aria-label={`Emitir nota fiscal: ${nome}`} onClick={() => void emitirNota()}>Emitir nota fiscal</button> : null}
      </div>
    </li>
  );
}
