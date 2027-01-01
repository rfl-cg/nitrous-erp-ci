import { useCallback, useEffect, useRef, useState } from "react";
import { hojeISO } from "../../../web/src/lib/datas.ts";
import { ApiError, baixar, get, msgErro } from "../api";
import { hora, num } from "../format";
import type { EmpresasPagina } from "../tipos";
import { Barra, Card, Chip, ErroCaixa, Esqueleto, Estado, Grafico, Kpi, rotulosDias, useCarga, useDebounce, useToast, Vazio, type Carga } from "../ui";
import { DetalheRegistro } from "./logs-detalhe";
import {
  AREAS, avisoDoArquivo, consulta, doEndereco, falhas, GRAVIDADE, GRAVIDADES, JANELA, noEndereco, PERIODOS, POR_PAGINA, quando, SEM_FILTRO, TECNICOS, TIPOS,
  type Filtro,
} from "./logs-filtro";
import type { Fonte, PaginaRegistros, Registro, ResumoRegistros } from "./logs.tipos";
import "./logs.css";

// REG-04: tudo o que aconteceu no ERP, de todas as empresas, como a consulta da REG-03 responde. Nenhum conteúdo de cliente.

const AO_VIVO_MS = 10_000;
const RESUMO_MS = 60_000;

/**
 * Lista da central. Cada resposta vale só para o pedido mais novo (a de um filtro antigo é descartada). Com `vivo`, relê a cada 10 s
 * com a aba visível; no limite de consultas (429) espera o tempo pedido pelo servidor.
 */
function useLista(chave: string, buscar: () => Promise<PaginaRegistros>, vivo: boolean) {
  const [estado, setEstado] = useState<{ chave?: string; dados?: PaginaRegistros; erro?: unknown; espera: number }>({ espera: 0 });
  const seq = useRef(0);
  const emCurso = useRef(false);
  const esperaAte = useRef(0);
  const ref = useRef({ chave, buscar });
  ref.current = { chave, buscar };
  const carregar = useCallback((silencioso: boolean) => {
    const n = ++seq.current;
    const pedido = ref.current.chave;
    emCurso.current = true;
    if (!silencioso) setEstado((e) => ({ ...e, erro: undefined }));
    ref.current.buscar().then(
      (dados) => {
        if (n !== seq.current) return;
        emCurso.current = false;
        esperaAte.current = 0;
        setEstado({ chave: pedido, dados, espera: 0 });
      },
      (erro) => {
        if (n !== seq.current) return;
        emCurso.current = false;
        const espera = erro instanceof ApiError && erro.status === 429 ? (erro.retryAfterS ?? 60) : 0;
        esperaAte.current = Date.now() + espera * 1000;
        // releitura automática que falha mantém a lista e avisa; pedido novo que falha não mostra a lista de outro filtro
        setEstado((e) => ({ chave: pedido, dados: silencioso ? e.dados : undefined, erro, espera }));
      },
    );
  }, []);
  useEffect(() => carregar(false), [chave, carregar]);
  useEffect(() => {
    if (!vivo) return;
    const t = setInterval(() => {
      if (document.visibilityState === "visible" && !emCurso.current && Date.now() >= esperaAte.current) carregar(true);
    }, AO_VIVO_MS);
    return () => clearInterval(t);
  }, [vivo, carregar]);
  return { ...estado, atualizando: estado.chave !== chave, recarregar: () => carregar(false) };
}

function useAbaVisivel() {
  const [visivel, setVisivel] = useState(() => document.visibilityState === "visible");
  useEffect(() => {
    const f = () => setVisivel(document.visibilityState === "visible");
    document.addEventListener("visibilitychange", f);
    return () => document.removeEventListener("visibilitychange", f);
  }, []);
  return visivel;
}

export function LogsTela() {
  const [inicial] = useState(doEndereco);
  const [filtro, setFiltro] = useState(inicial.filtro);
  const [pagina, setPagina] = useState(inicial.pagina);
  const [vivo, setVivo] = useState(inicial.vivo);
  const [aberto, setAberto] = useState<Registro | null>(null);
  const [exportando, setExportando] = useState(false);
  // período da lista, preso à resposta do filtro atual, para a paginação não deslizar
  const janela = useRef<{ filtro: string; de: string; ate: string }>(undefined);
  const toast = useToast();
  const q = useDebounce(filtro.q, 300);
  const f: Filtro = { ...filtro, q };
  const tecnicos = filtro.tipo === "tecnicos";
  const visivel = useAbaVisivel();
  const aoVivo = vivo && pagina === 1 && !aberto && !tecnicos;

  const chaveFiltro = JSON.stringify(f);
  const parametros = () => {
    const presa = pagina > 1 && janela.current?.filtro === chaveFiltro ? { de: janela.current.de, ate: janela.current.ate } : undefined;
    const p = consulta(f, presa);
    p.set("page", String(pagina));
    p.set("per_page", String(POR_PAGINA));
    return p;
  };
  const chave = JSON.stringify([f, pagina]);
  const lista = useLista(chave, () => get<PaginaRegistros>("/plataforma/registros?" + parametros()), aoVivo);
  // a resposta só é «do filtro atual» depois que a busca digitada foi aplicada e o pedido voltou
  const ocupada = lista.atualizando || q !== filtro.q;
  const daVez = ocupada ? undefined : lista.dados;
  useEffect(() => {
    if (daVez && (pagina === 1 || janela.current?.filtro !== chaveFiltro)) janela.current = { filtro: chaveFiltro, de: daVez.de, ate: daVez.ate };
  }, [daVez]); // eslint-disable-line react-hooks/exhaustive-deps
  const cada = aoVivo && !lista.espera ? RESUMO_MS : 0;
  const hoje = useCarga(() => get<ResumoRegistros>("/plataforma/registros/resumo?" + consulta(SEM_FILTRO)), [], cada);
  const periodo = useCarga(
    () => get<ResumoRegistros>("/plataforma/registros/resumo?" + consulta(f)),
    [q, filtro.area, filtro.empresa, filtro.periodo, filtro.tipo, filtro.gravidade],
    cada,
  );
  const empresas = useCarga(() => get<EmpresasPagina>("/plataforma/empresas?ordem=nome&por_pagina=200"), []);

  useEffect(() => noEndereco(filtro, pagina, vivo), [filtro, pagina, vivo]);
  const mudar = (parte: Partial<Filtro>) => { setFiltro((a) => ({ ...a, ...parte })); setPagina(1); };
  const filtrando = (Object.keys(SEM_FILTRO) as (keyof Filtro)[]).some((k) => filtro[k] !== SEM_FILTRO[k]);
  const limpar = () => mudar(SEM_FILTRO);

  const exportar = async () => {
    setExportando(true);
    try {
      const arquivo = await baixar("/plataforma/registros/exportar?" + consulta(filtro));
      // o próprio arquivo avisa quando não traz tudo
      const avisos = (await arquivo.text()).split(/\r?\n/).flatMap((l) => l.match(/^"?(Atenção: [^";]+)/)?.[1] ?? []);
      // blob-url:ok revogada 10 s depois, já com o download iniciado (o console não importa o useUrlLocal do web)
      const url = URL.createObjectURL(arquivo);
      const a = document.createElement("a");
      a.href = url;
      a.download = `registros-${hojeISO()}.csv`;
      a.click();
      setTimeout(() => URL.revokeObjectURL(url), 10_000);
      toast(avisos[0] ? avisoDoArquivo(avisos[0]) : "Arquivo CSV gerado");
    } catch (e) {
      toast(msgErro(e, "Não foi possível exportar os registros. Tente novamente."));
    } finally {
      setExportando(false);
    }
  };

  const pausa = !vivo ? "" : tecnicos ? "" : aberto ? "Pausado enquanto o registro está aberto" : pagina > 1 ? "Pausado fora da primeira página"
    : !visivel ? "Pausado com a aba em segundo plano" : lista.espera ? `Limite de consultas atingido. Nova leitura em ${num(lista.espera)} s` : "A cada 10 segundos";

  return (
    <section className="scr logs" aria-labelledby="h-logs">
      <div className="page-head">
        <div>
          <h1 id="h-logs">Central de registros</h1>
          <p className="note">Alterações, acessos, integrações e ações do console de todas as empresas. Dados de clientes não são exibidos.</p>
        </div>
        {!tecnicos ? (
          <div className="actions">
            <button className="btn" onClick={exportar} disabled={exportando} aria-busy={exportando}>{exportando ? "Exportando…" : "Exportar CSV"}</button>
          </div>
        ) : null}
      </div>

      <Numeros c={hoje} />

      <div className="card logs-lista">
        <div className="toolbar">
          <input className="in" type="search" name="q" autoComplete="off" spellCheck={false} maxLength={100} aria-label="Buscar nos registros"
            placeholder="Ação ou código da operação…" value={filtro.q} onChange={(e) => mudar({ q: e.target.value })} />
          <select className="sel" name="area" aria-label="Área" value={filtro.area} onChange={(e) => mudar({ area: e.target.value })}>
            <option value="">Todas as áreas</option>
            {Object.entries(AREAS).map(([v, n]) => <option key={v} value={v}>{n}</option>)}
          </select>
          <select className="sel" name="empresa" aria-label="Empresa" value={filtro.empresa} onChange={(e) => mudar({ empresa: e.target.value })}>
            <option value="">Todas as empresas</option>
            {filtro.empresa && !empresas.dados?.itens.some((e) => e.id === filtro.empresa) ? <option value={filtro.empresa}>Empresa selecionada</option> : null}
            {empresas.dados?.itens.map((e) => <option key={e.id} value={e.id}>{e.nome}</option>)}
          </select>
          <select className="sel" name="periodo" aria-label="Período" value={filtro.periodo} onChange={(e) => mudar({ periodo: e.target.value })}>
            {PERIODOS.map(([v, n]) => <option key={v} value={v}>{n}</option>)}
          </select>
        </div>
        {empresas.erro ? <p className="note logs-nota" role="status">Não foi possível carregar a lista de empresas. <button className="btn sm" onClick={empresas.recarregar}>Carregar empresas</button></p> : null}
        <div className="toolbar">
          <div className="seg logs-seg" role="group" aria-label="Tipo de registro">
            {TIPOS.map(([v, n]) => <button key={v} type="button" aria-pressed={filtro.tipo === v} onClick={() => mudar({ tipo: v })}>{n}</button>)}
          </div>
          <div className="seg logs-seg tres" role="group" aria-label="Gravidade">
            {GRAVIDADES.map(([v, n]) => <button key={v} type="button" aria-pressed={filtro.gravidade === v} onClick={() => mudar({ gravidade: v })}>{n}</button>)}
          </div>
          <span className="grow" />
          <span className="logs-vivo">
            <span className="muted" aria-live="polite">{pausa}</span>
            <span id="logs-vivo-r">Ao vivo</span>
            <button type="button" className="sw" role="switch" aria-checked={vivo} aria-labelledby="logs-vivo-r" onClick={() => setVivo((v) => !v)} />
          </span>
        </div>

        <div role="status">
          {!tecnicos && lista.dados ? <Indisponiveis fontes={lista.dados.fontes} /> : null}
          {daVez && daVez.items.length === 0 ? <span className="logs-leitor">A consulta não trouxe registros.</span> : null}
        </div>

        {tecnicos ? (
          <div className="card-b"><Vazio titulo={TECNICOS} texto="Escolha outro tipo para consultar alterações, acessos, integrações e ações do console." /></div>
        ) : lista.erro && !lista.dados ? (
          <div className="card-b logs-erro">
            <ErroCaixa erro={lista.erro} tentar={lista.recarregar} />
            {filtrando ? <button className="btn sm" onClick={limpar}>Limpar filtros</button> : null}
          </div>
        ) : !lista.dados ? (
          <div className="card-b"><Esqueleto linhas={6} /></div>
        ) : (
          <div className={lista.atualizando ? "logs-velho" : undefined} aria-busy={lista.atualizando}>
            {lista.erro ? <p className="note logs-nota" role="status"><Chip tom="warn">Sem atualização</Chip> {msgErro(lista.erro, "Não foi possível atualizar.")} A lista exibida é a da última leitura.</p> : null}
            <Registros p={lista.dados} pagina={pagina} ocupada={ocupada} filtrando={filtrando} abrir={setAberto} limpar={limpar} irPara={setPagina} atualizar={lista.recarregar} />
          </div>
        )}
      </div>

      <div className="grid">
        {!tecnicos ? <Graficos c={periodo} /> : null}
        <Guarda />
      </div>
      <DetalheRegistro registro={aberto} fechar={() => setAberto(null)} />
    </section>
  );
}

function Indisponiveis({ fontes }: { fontes: Fonte[] }) {
  return (
    <>
      {falhas(fontes).map((x) => (
        <p key={x.nome} className="note logs-nota"><Chip tom="warn">Fonte indisponível</Chip> {x.nome}: {x.motivo}</p>
      ))}
    </>
  );
}

function Numeros({ c }: { c: Carga<ResumoRegistros> }) {
  if (c.erro && !c.dados) return <div className="logs-kpi-erro"><ErroCaixa erro={c.erro} tentar={c.recarregar} /></div>;
  const d = c.dados;
  const incompleto = !!d && falhas(d.fontes).length > 0;
  const parcial = c.erro ? "sem atualização: última leitura" : incompleto ? "contagem parcial: há fonte sem resposta" : "";
  // zero com fonte fora não é zero: não há como saber
  const v = (n?: number) => (n === undefined ? "…" : incompleto && n === 0 ? "—" : num(n));
  return (
    <div className="grid kpis">
      <Kpi rotulo="Registros hoje" valor={v(d?.total)} sub={parcial || "todas as empresas"} />
      <Kpi rotulo="Erros hoje" valor={v(d?.erros)} sub={parcial || "falhas registradas"} />
      <Kpi rotulo="Avisos hoje" valor={v(d?.avisos)} sub={parcial || "recusas e ocorrências a conferir"} />
      <Kpi rotulo="Áreas com registros hoje" valor={v(d?.areas)} sub={parcial || `de ${Object.keys(AREAS).length} áreas`} />
    </div>
  );
}

function Registros({ p, pagina, ocupada, filtrando, abrir, limpar, irPara, atualizar }: {
  p: PaginaRegistros; pagina: number; ocupada: boolean; filtrando: boolean;
  abrir: (r: Registro) => void; limpar: () => void; irPara: (n: number) => void; atualizar: () => void;
}) {
  // total_exato falso: passou do teto de contagem (5.000), a contagem de uma fonte falhou ou a fonte não respondeu
  const parcial = falhas(p.fontes).length > 0;
  const acimaDoTeto = p.total > JANELA;
  const conhecidos = p.total_exato ? p.total : Math.max(p.total, (pagina - 1) * p.per_page + p.items.length);
  const contagem = `${num(conhecidos)} ${conhecidos === 1 ? "registro" : "registros"}`;
  const total = acimaDoTeto ? `Mais de ${num(JANELA)} registros` : parcial ? `${contagem} nas fontes que responderam` : p.total_exato ? contagem : `Pelo menos ${contagem}`;
  // sem total exato, quem diz se há mais é a página cheia
  const fim = pagina * p.per_page >= JANELA || (!p.total_exato && !acimaDoTeto ? p.items.length < p.per_page : pagina * p.per_page >= p.total);
  const semAnterior = pagina <= 1;
  if (p.items.length === 0)
    return (
      <div className="card-b">
        <Vazio titulo={pagina > 1 ? "Nenhum registro nesta página" : parcial ? "Nenhum registro nas fontes que responderam" : filtrando ? "Nenhum registro com esses filtros" : "Nenhum registro hoje"}
          texto={pagina > 1 ? "A lista pode ter mudado desde a abertura deste endereço." : parcial ? "Pode haver registros na fonte indisponível. Atualize a lista em instantes." : filtrando ? "Altere a busca, o período ou os filtros." : "As operações do ERP e do console aparecem aqui."}>
          {parcial ? <button className="btn sm" onClick={atualizar}>Atualizar a lista</button> : null}
          {filtrando ? <button className="btn sm" onClick={limpar}>Limpar filtros</button> : null}
          {pagina > 1 ? <button className="btn sm" onClick={() => irPara(1)}>Voltar à primeira página</button> : null}
        </Vazio>
      </div>
    );
  return (
    <>
      <div className="tw stack">
        <table className="tbl-cards">
          <thead><tr><th>Registro</th><th>Data e hora</th><th>Gravidade</th><th>Empresa</th><th>Usuário ou agente</th><th className="r">Ação</th></tr></thead>
          <tbody>
            {p.items.map((r) => (
              <tr key={`${r.fonte}-${r.id}`} data-id={r.id} onClick={() => abrir(r)}>
                <td className="logs-quebra"><b>{r.rotulo}</b><span className="sub">{r.area_nome}</span></td>
                <td data-l="Data e hora" className="num logs-hora">{quando(r.quando)}</td>
                <td data-l="Gravidade"><Chip tom={GRAVIDADE[r.gravidade].tom}>{GRAVIDADE[r.gravidade].rotulo}</Chip></td>
                <td data-l="Empresa" className="logs-quebra">{r.empresa_nome || <span className="muted">Nenhuma</span>}</td>
                <td data-l="Usuário ou agente" className="logs-quebra">{r.usuario || r.agente || <span className="muted">Não informado</span>}</td>
                <td className="r">
                  <button className="btn sm" aria-label={`Abrir o registro ${r.rotulo}, ${quando(r.quando)}`} onClick={(e) => { e.stopPropagation(); abrir(r); }}>Abrir</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="pager logs-pager">
        <span className="grow num" aria-live="polite">{ocupada ? "Carregando…" : `${total} · página ${num(pagina)}`}</span>
        {/* aria-disabled em vez de disabled: o foco continua no botão */}
        <button className="btn sm" aria-disabled={ocupada || semAnterior} onClick={() => !ocupada && !semAnterior && irPara(pagina - 1)}>Anterior</button>
        <button className="btn sm" aria-disabled={ocupada || fim} onClick={() => !ocupada && !fim && irPara(pagina + 1)}>Próxima</button>
      </div>
      {pagina * p.per_page >= JANELA && acimaDoTeto ? <p className="note logs-nota">A consulta mostra até 5.000 registros. Reduza o período ou use os filtros.</p> : null}
    </>
  );
}

// ordem de empilhamento conferida para daltonismo (dataviz): azul, laranja, violeta
const SERIES = [["info", "Informação", "--c1"], ["erro", "Erro", "--c2"], ["aviso", "Aviso", "--c3"]] as const;

function Graficos({ c }: { c: Carga<ResumoRegistros> }) {
  const porHora = c.dados?.intervalo !== "dia";
  const velho = c.carregando && c.dados ? " logs-velho" : "";
  const semAtualizar = c.erro && c.dados ? <p className="note"><Chip tom="warn">Sem atualização</Chip> Exibidos os números da última leitura.</p> : null;
  return (
    <>
      <Card classe={"s8" + velho} titulo={porHora ? "Registros por hora" : "Registros por dia"} sub="com os filtros da lista">
        <Estado c={c} linhas={5}>{(d) => {
          if (d.total === 0)
            return (
              <>
                {semAtualizar}
                <Indisponiveis fontes={d.fontes} />
                <p className="note">{falhas(d.fontes).length ? "Não foi possível conferir todas as fontes." : "Nenhum registro no período."}</p>
              </>
            );
          const rotulos = porHora ? d.pontos.map((p) => hora(p.inicio)) : rotulosDias(d.pontos.map((p) => p.inicio.slice(0, 10)));
          return (
            <>
              {semAtualizar}
              <Indisponiveis fontes={d.fontes} />
              <div className="legend">{SERIES.map(([k, n, cor]) => <span key={k}><i style={{ background: `var(${cor})` }} />{n}</span>)}</div>
              <Grafico tipo="stack" rotulos={rotulos} series={SERIES.map(([k, n, cor]) => ({ nome: n, cor, v: d.pontos.map((p) => p[k]) }))} />
              <details className="logs-numeros">
                <summary>Ver os números do gráfico</summary>
                <div className="tw">
                  <table>
                    <thead><tr><th>{porHora ? "Hora" : "Dia"}</th>{SERIES.map(([k, n]) => <th key={k} className="r">{n}</th>)}</tr></thead>
                    <tbody>{d.pontos.map((p, i) => <tr key={p.inicio}><td className="num">{rotulos[i]}</td>{SERIES.map(([k]) => <td key={k} className="r num">{num(p[k])}</td>)}</tr>)}</tbody>
                  </table>
                </div>
              </details>
            </>
          );
        }}</Estado>
      </Card>
      <Card classe={"s4" + velho} titulo="Erros por área" sub="no período">
        <Estado c={c} linhas={4}>{(d) => d.erros_por_area.length === 0
          ? <p className="note">{falhas(d.fontes).length ? "Não foi possível conferir todas as fontes." : "Nenhum erro no período."}</p>
          : <>{d.erros_por_area.map((a) => <Barra key={a.area} rotulo={a.nome} v={a.total} max={d.erros_por_area[0].total} texto={num(a.total)} cor="c2" />)}</>}</Estado>
      </Card>
    </>
  );
}

// as regras reais: platform/audit/expurgo.go, platform/acessolog (expurgo desligado por padrão) e platform/retencao
const GUARDA = [
  ["Alterações", "Fichas de clientes, fornecedores, funcionários, transportadoras, produtos e serviços, pedidos, compras, lançamentos, boletos e notas fiscais: sem exclusão. Demais alterações, inclusive de usuários, permissões e configurações: 6 meses."],
  ["Acessos", "12 meses por padrão (cada empresa escolhe de 6 a 60). A exclusão só ocorre quando ativada no servidor."],
  ["Integrações", "180 dias."],
  ["Avisos do banco", "Sem exclusão por prazo. São excluídos quando a conexão bancária é removida."],
  ["Eventos de notas fiscais", "Sem exclusão."],
  ["Ações deste console", "Sem exclusão."],
  ["Registros técnicos", "Não são armazenados."],
];

function Guarda() {
  return (
    <Card classe="s12" titulo="Prazo de guarda dos registros">
      <dl className="logs-dl logs-guarda">
        {GUARDA.map(([t, v]) => <div key={t}><dt>{t}</dt><dd>{v}</dd></div>)}
      </dl>
    </Card>
  );
}
