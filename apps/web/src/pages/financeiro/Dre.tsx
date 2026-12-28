import { msgErroLeitura } from "../../lib/erro";
import { imprimirDocumento } from "../../lib/documentos";
import type { Schemas } from "@nitrous/api-client";
import { CalendarBlank, FileXls, Funnel, GearSix, Printer } from "@phosphor-icons/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { Fragment, useMemo, useState } from "react";
import { salvarCsv } from "../../lib/csv";
import { NOMES_MES, capitalizar, intervaloDoMes } from "../../lib/datas.ts";
import { api, useMe } from "../../lib/session";
import { Empty, Field, Popover, Select, Spinner } from "../../ui/ui";
import { ErroApoio } from "../../ui/ErroCarregar";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { FinTabs, mv, OQUE, useFinCategorias } from "./comum";
import { useCentros } from "../../lib/listas-apoio";
import { virgula } from "../../lib/numeros";
import { DreLancamentos, type CelulaDRE, type FiltrosDRE } from "./DreLancamentos";

type Busca = { loja: string; buscarPor: "movimentacao" | "competencia"; de: string; ate: string; situacao: string; centro: string; categoria: string; transf: boolean };

const MESES = NOMES_MES.map(capitalizar);
const mesDoPeriodo = (deslocar: number) => intervaloDoMes(deslocar).de.slice(0, 7); // «AAAA-MM» do mês de hoje (Brasília) deslocado
const rotuloMes = (k: string) => `${MESES[Number(k.slice(5)) - 1].slice(0, 3).toLowerCase()} ${k.slice(0, 4)}`;

function padrao(): Busca {
  return { loja: "", buscarPor: "movimentacao", de: mesDoPeriodo(-2), ate: mesDoPeriodo(0), situacao: "", centro: "", categoria: "", transf: true };
}

/** Mês + ano em dois selects (o formato "AAAA-MM" que a API recebe). */
function MesAno({ valor, onChange, rotulo }: { valor: string; onChange: (v: string) => void; rotulo: string }) {
  const ano = Number(valor.slice(0, 4));
  const anos = Array.from({ length: new Date().getFullYear() + 2 - 2017 }, (_, i) => 2017 + i);
  return (
    <Field label={rotulo}>
      <div className="fin-mesano">
        <select value={Number(valor.slice(5))} onChange={(e) => onChange(`${ano}-${String(e.target.value).padStart(2, "0")}`)} aria-label={`${rotulo}: mês`}>
          {MESES.map((m, i) => (
            <option key={m} value={i + 1}>
              {m}
            </option>
          ))}
        </select>
        <select value={ano} onChange={(e) => onChange(`${e.target.value}-${valor.slice(5)}`)} aria-label={`${rotulo}: ano`}>
          {anos.map((a) => (
            <option key={a} value={a}>
              {a}
            </option>
          ))}
        </select>
      </div>
    </Field>
  );
}


function exportarCSV(dre: Schemas["DRE"]) {
  const linhas = [["Categoria", ...dre.meses.map((m) => m.rotulo), "Total"]];
  for (const l of dre.linhas) linhas.push([(l.nivel === 2 ? "    " : "") + l.nome, ...l.valores.map(virgula), virgula(l.total)]);
  if (dre.fora_dre_total !== "0.00") linhas.push(["Fora da DRE", ...dre.fora_dre.map(virgula), virgula(dre.fora_dre_total)]);
  salvarCsv(linhas, `dre-gerencial-${dre.de.slice(0, 7)}-a-${dre.ate.slice(0, 7)}.csv`);
}

export function DreGerencial() {
  const me = useMe();
  const centros = useCentros();
  const categorias = useFinCategorias();
  const [busca, setBusca] = useState<Busca>(padrao);
  const [rascunho, setRascunho] = useState<Busca>(busca);
  const [avancada, setAvancada] = useState(false);
  const [abertos, setAbertos] = useState<Set<string>>(new Set());

  const filtros: FiltrosDRE = {
    loja_id: busca.loja || undefined,
    buscar_por: busca.buscarPor,
    de: busca.de,
    ate: busca.ate,
    situacao: busca.situacao as FiltrosDRE["situacao"],
    centro_custo_id: busca.centro || undefined,
    categoria_id: busca.categoria || undefined,
    exibir_transferencias: busca.transf,
  };
  const dre = useQuery({
    queryKey: ["fin-dre", busca],
    queryFn: () => api.call(api.client.GET("/financeiro/dre", { params: { query: filtros } })),
  });
  const [celulaAberta, setCelulaAberta] = useState<CelulaDRE | null>(null);

  const aplicar = (b: Busca) => {
    setBusca(b);
    setRascunho(b);
  };
  const periodoRapido = (deslocar: number) => {
    const k = mesDoPeriodo(deslocar);
    aplicar({ ...busca, de: k, ate: k });
  };

  const grupos = useMemo(() => {
    const out: { grupo: Schemas["DRELinha"]; filhas: Schemas["DRELinha"][] }[] = [];
    for (const l of dre.data?.linhas ?? []) {
      if (l.nivel === 1) out.push({ grupo: l, filhas: [] });
      else out[out.length - 1]?.filhas.push(l);
    }
    return out;
  }, [dre.data]);
  const idsComFilhas = grupos.filter((g) => g.filhas.length > 0).map((g) => g.grupo.id ?? "");
  const todosAbertos = idsComFilhas.length > 0 && idsComFilhas.every((id) => abertos.has(id));
  const alternar = (id: string) =>
    setAbertos((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });

  const catGrupos = (categorias.data ?? []).filter((c) => !c.parent_id && c.tipo !== "totalizador");
  const classeTipo = (tipo: string) => (tipo === "receita" ? "g-rec" : tipo === "despesa" ? "g-des" : "g-res");
  // LX-14a: todo valor diferente de zero abre os lançamentos que o formam
  const celula = (v: string, nome: string, alvo: CelulaDRE["alvo"], coluna: string) => (
    <td className={`r num ${Number(v) < 0 ? "fin-neg" : ""}`}>
      {Number(v) === 0 ? (
        mv(v)
      ) : (
        <button type="button" className="dre-cel" onClick={() => setCelulaAberta({ titulo: `${nome} · ${coluna}`, alvo })} title="Ver os lançamentos">
          {mv(v)}
        </button>
      )}
    </td>
  );
  /** As células de uma linha: um valor por mês e o total do período. */
  const celulas = (valores: string[], total: string, nome: string, alvo: CelulaDRE["alvo"]) => (
    <>
      {valores.map((v, i) => (
        <Fragment key={i}>{celula(v, nome, { ...alvo, mes: dre.data?.meses[i]?.chave }, dre.data?.meses[i]?.rotulo ?? "")}</Fragment>
      ))}
      {celula(total, nome, alvo, "Total do período")}
    </>
  );
  const loja = busca.loja === "todas" ? "Todas as lojas" : me.data?.loja_atual?.nome;

  return (
    <>
      <div className="page-head fin-cab reveal fin-noprint">
        <div>
          <div className="eyebrow">Financeiro</div>
          <h1>DRE gerencial</h1>
        </div>
        <div className="actions">
          <Link to="/financeiro/auxiliares" search={{ aba: "dre" } as never} className="btn" data-testid="configurar-dre">
            <GearSix className="ic" />
            Configurar DRE
          </Link>
          <Popover
            align="right"
            trigger={gatilhoMais()}
          >
            {(close) => (
              <>
                <button className="it" disabled={!dre.data} onClick={() => (close(), imprimirDocumento())} data-testid="dre-imprimir">
                  <Printer className="ic" />
                  Imprimir <span className="fin-sp">layout sem print</span>
                </button>
                <button className="it" disabled={!dre.data} onClick={() => (close(), dre.data && exportarCSV(dre.data))} data-testid="dre-exportar">
                  <FileXls className="ic" />
                  Exportar <span className="fin-sp">colunas sem print</span>
                </button>
              </>
            )}
          </Popover>
          <Popover
            align="right"
            trigger={({ toggle, ref, open }) => (
              <button ref={ref} className="btn" onClick={toggle} aria-expanded={open} data-testid="dre-periodo">
                <CalendarBlank className="ic" />
                {rotuloPeriodo(busca.de, busca.ate)}
              </button>
            )}
          >
            {(close) => (
              <div className="periodo-pop">
                <div className="h">Período</div>
                {[
                  ["Mês passado", -1],
                  ["Este mês", 0],
                  ["Próximo mês", 1],
                ].map(([l, d]) => (
                  <button key={l} className="it" onClick={() => (periodoRapido(d as number), close())}>
                    {l}
                  </button>
                ))}
                <button className="it" onClick={() => (setAvancada(true), close())}>
                  Selecione o período
                </button>
                <div className="hint-pop">O padrão abre três meses.</div>
              </div>
            )}
          </Popover>
          <button className="icon-btn" aria-label="Busca avançada" aria-pressed={avancada} onClick={() => setAvancada((v) => !v)} data-testid="dre-busca">
            <Funnel className="ic" />
          </button>
        </div>
      </div>
      <div className="fin-noprint">
        <FinTabs />
      </div>

      {avancada && (
        <div className="fin-busca reveal fin-noprint" data-testid="dre-busca-avancada">
          <ErroApoio consultas={[[centros, OQUE.centros], [categorias, OQUE.categorias]]} />
          <div className="fgrid g4">
            <Field label="Loja">
              <Select value={rascunho.loja} onChange={(e) => setRascunho({ ...rascunho, loja: e.target.value })} options={[{ value: "", label: me.data?.loja_atual?.nome ?? "Loja atual" }, { value: "todas", label: "Todas as lojas" }]} aria-label="Loja" />
            </Field>
            <Field label="Buscar por" hint={rascunho.buscarPor === "movimentacao" ? "Movimentação = data da baixa" : "Competência = mês a que o lançamento se refere"}>
              <Select value={rascunho.buscarPor} onChange={(e) => setRascunho({ ...rascunho, buscarPor: e.target.value as Busca["buscarPor"] })} options={[{ value: "movimentacao", label: "Data de movimentação" }, { value: "competencia", label: "Data de competência" }]} aria-label="Buscar por" />
            </Field>
            <MesAno rotulo="Período inicial" valor={rascunho.de} onChange={(v) => setRascunho({ ...rascunho, de: v, ate: v > rascunho.ate ? v : rascunho.ate })} />
            <MesAno rotulo="Período final" valor={rascunho.ate} onChange={(v) => setRascunho({ ...rascunho, ate: v, de: v < rascunho.de ? v : rascunho.de })} />
            <Field label="Situação">
              <Select value={rascunho.situacao} onChange={(e) => setRascunho({ ...rascunho, situacao: e.target.value })} options={[{ value: "em_aberto", label: "Em aberto" }, { value: "em_atraso", label: "Em atraso" }, { value: "pago", label: "Pago" }]} placeholder="Todas" aria-label="Situação" />
            </Field>
            <Field label="Centro de custo">
              <Select value={rascunho.centro} onChange={(e) => setRascunho({ ...rascunho, centro: e.target.value })} options={(centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))} placeholder="Todos" aria-label="Centro de custo" />
            </Field>
            <Field label="Categoria">
              <select value={rascunho.categoria} onChange={(e) => setRascunho({ ...rascunho, categoria: e.target.value })} aria-label="Categoria">
                <option value="">Todas</option>
                {catGrupos.map((g) => (
                  <optgroup key={g.id} label={g.nome}>
                    <option value={g.id}>Todo o grupo</option>
                    {(categorias.data ?? [])
                      .filter((c) => c.parent_id === g.id)
                      .map((c) => (
                        <option key={c.id} value={c.id}>
                          {c.nome}
                        </option>
                      ))}
                  </optgroup>
                ))}
              </select>
            </Field>
            <label className="f fin-check">
              <span>&nbsp;</span>
              <span className="ck">
                <input type="checkbox" checked={rascunho.transf} onChange={(e) => setRascunho({ ...rascunho, transf: e.target.checked })} /> Exibir transferências
              </span>
            </label>
          </div>
          <div className="acts">
            <button className="btn" onClick={() => aplicar(padrao())}>
              Limpar
            </button>
            <button className="btn primary" onClick={() => aplicar(rascunho)} data-testid="dre-buscar">
              Buscar
            </button>
          </div>
        </div>
      )}

      <div className="toolbar reveal fin-noprint">
        <span className="chip on">
          Loja <b>{loja}</b>
        </span>
        <span className="chip on">
          Buscar por <b>{busca.buscarPor === "movimentacao" ? "Data de movimentação" : "Data de competência"}</b>
        </span>
        {!busca.transf && <span className="chip on">Sem transferências</span>}
        {busca.situacao && <span className="chip on">Situação <b>{{ em_aberto: "Em aberto", em_atraso: "Em atraso", pago: "Pago" }[busca.situacao]}</b></span>}
        <button className="chip" onClick={() => setAbertos(todosAbertos ? new Set() : new Set(idsComFilhas))} data-testid="dre-expandir">
          {todosAbertos ? "Recolher tudo" : "Expandir tudo"}
        </button>
      </div>
      <p className="fin-print-cab">
        DRE gerencial · {loja} · {rotuloPeriodo(busca.de, busca.ate)} · por {busca.buscarPor === "movimentacao" ? "data de movimentação" : "data de competência"}
      </p>

      {dre.isLoading ? (
        <Spinner />
      ) : dre.error || !dre.data ? (
        <Empty title="Não foi possível montar a DRE" text={msgErroLeitura(dre.error)} />
      ) : (
        <div className="table-wrap matriz-dre reveal">
          <table aria-label="DRE gerencial" className="fin-dre" data-testid="dre-tabela">
            <thead>
              <tr>
                <th>Categoria</th>
                {dre.data.meses.map((m) => (
                  <th key={m.chave} className="r">
                    {m.rotulo}
                  </th>
                ))}
                <th className="r">Total</th>
              </tr>
            </thead>
            <tbody>
              {grupos.map(({ grupo, filhas }) => {
                const id = grupo.id ?? "";
                const aberto = abertos.has(id);
                return (
                  <Fragment key={id}>
                    <tr className={`g ${classeTipo(grupo.tipo)}${/^pró-labore(?:$|[ (])/i.test(grupo.nome) ? " fin-indicador-prolabore" : ""}`} data-testid={`dre-grupo-${grupo.nome}`}>
                      <td>
                        {filhas.length > 0 ? (
                          <button className="tg" onClick={() => alternar(id)} aria-expanded={aberto} aria-label={`${aberto ? "Recolher" : "Expandir"} ${grupo.nome}`}>
                            {aberto ? "−" : "+"}
                          </button>
                        ) : (
                          <span className="tg fixo" title={grupo.tipo === "totalizador" ? "Totalizador: acumula os grupos acima" : undefined}>
                            {grupo.tipo === "totalizador" ? "=" : ""}
                          </span>
                        )}
                        {grupo.nome}
                      </td>
                      {celulas(grupo.valores, grupo.total, grupo.nome, { linha: id })}
                    </tr>
                    {aberto &&
                      filhas.map((l, i) => (
                        <tr key={l.id ?? `s${i}`} className={`filha ${classeTipo(l.tipo)}`}>
                          <td>
                            {l.nome}
                            {l.padrao && <span className="fin-padrao">Padrão</span>}
                          </td>
                          {celulas(l.valores, l.total, l.nome, l.id ? { linha: l.id } : { linha: l.grupo_id ?? "", proprias: true })}
                        </tr>
                      ))}
                  </Fragment>
                );
              })}
              {dre.data.fora_dre_total !== "0.00" && (
                <tr className="fora" title="Lançamentos de contas do plano que não estão em nenhuma categoria ativa da DRE">
                  <td>Fora da DRE</td>
                  {celulas(dre.data.fora_dre, dre.data.fora_dre_total, "Fora da DRE", { fora: true })}
                </tr>
              )}
            </tbody>
          </table>
        </div>
      )}
      <div className="fin-banner reveal fin-noprint">
        <div>
          Os grupos somam as contas do plano vinculadas a cada categoria (em <b>Configurar DRE</b>). Receitas entram com sinal positivo e despesas com negativo; os totalizadores (=) acumulam os grupos acima.
          Por <b>data de movimentação</b>, entram as baixas do período, e juros, multas, descontos e tarifas caem nas categorias <b>Padrão</b>; por <b>competência</b>, entra o total de cada lançamento no mês a que ele se refere.
          Contas fora de qualquer categoria ativa aparecem em <b>Fora da DRE</b>. <span className="fin-sp">comparativo, impressão e exportação: sem print</span>
        </div>
      </div>
      {celulaAberta && <DreLancamentos celula={celulaAberta} filtros={filtros} onClose={() => setCelulaAberta(null)} />}
    </>
  );
}

function rotuloPeriodo(de: string, ate: string) {
  return de === ate ? rotuloMes(de) : `${rotuloMes(de)} - ${rotuloMes(ate)}`;
}
