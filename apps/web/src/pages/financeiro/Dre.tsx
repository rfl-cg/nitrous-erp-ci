import { msgErroLeitura } from "../../lib/erro";
import { imprimirDocumento } from "../../lib/documentos";
import { CalendarBlank, FileXls, Funnel, GearSix, Printer } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { Fragment, lazy } from "react";
import { VistaPorModo } from "../../lib/estado-da-tela";
import { Empty, Field, Popover, Select, Spinner } from "../../ui/ui";
import { ErroApoio } from "../../ui/ErroCarregar";
import { gatilhoMais } from "../../ui/GatilhoMais";
import { FinTabs, mv, OQUE } from "./comum";
import { DreLancamentos, type CelulaDRE } from "./DreLancamentos";
import { buscaDrePadrao, exportarDreCsv, MESES_DRE, rotuloPeriodoDre, useDreGerencial, type BuscaDRE } from "./dreRegras";

const DreCelular = lazy(() => import("./celular/DreCelular"));

export function DreGerencial() {
  return <VistaPorModo celular={<DreCelular />} mesa={<DreGerencialDeMesa />} />;
}

/** Mês + ano em dois selects (o formato "AAAA-MM" que a API recebe). */
export function MesAno({ valor, onChange, rotulo }: { valor: string; onChange: (v: string) => void; rotulo: string }) {
  const ano = Number(valor.slice(0, 4));
  const anos = Array.from({ length: new Date().getFullYear() + 2 - 2017 }, (_, i) => 2017 + i);
  return (
    <Field label={rotulo}>
      <div className="fin-mesano">
        <select value={Number(valor.slice(5))} onChange={(e) => onChange(`${ano}-${String(e.target.value).padStart(2, "0")}`)} aria-label={`${rotulo}: mês`}>
          {MESES_DRE.map((m, i) => (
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

function DreGerencialDeMesa() {
  const d = useDreGerencial({ carregarApoio: true });
  const classeTipo = (tipo: string) => (tipo === "receita" ? "g-rec" : tipo === "despesa" ? "g-des" : "g-res");

  // LX-14a: todo valor diferente de zero abre os lançamentos que o formam
  const celula = (v: string, nome: string, alvo: CelulaDRE["alvo"], coluna: string) => (
    <td className={`r num ${Number(v) < 0 ? "fin-neg" : ""}`}>
      {Number(v) === 0 ? (
        mv(v)
      ) : (
        <button type="button" className="dre-cel" onClick={() => d.setCelulaAberta({ titulo: `${nome} · ${coluna}`, alvo })} title="Ver os lançamentos">
          {mv(v)}
        </button>
      )}
    </td>
  );

  const celulas = (valores: string[], total: string, nome: string, alvo: CelulaDRE["alvo"]) => (
    <>
      {valores.map((v, i) => (
        <Fragment key={i}>{celula(v, nome, { ...alvo, mes: d.dre.data?.meses[i]?.chave }, d.dre.data?.meses[i]?.rotulo ?? "")}</Fragment>
      ))}
      {celula(total, nome, alvo, "Total do período")}
    </>
  );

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
          <Popover align="right" trigger={gatilhoMais()}>
            {(close) => (
              <>
                <button className="it" disabled={!d.dre.data} onClick={() => (close(), imprimirDocumento())} data-testid="dre-imprimir">
                  <Printer className="ic" />
                  Imprimir <span className="fin-sp">layout sem print</span>
                </button>
                <button className="it" disabled={!d.dre.data} onClick={() => (close(), d.dre.data && exportarDreCsv(d.dre.data))} data-testid="dre-exportar">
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
                {rotuloPeriodoDre(d.busca.de, d.busca.ate)}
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
                ].map(([l, des]) => (
                  <button key={l} className="it" onClick={() => (d.periodoRapido(des as number), close())}>
                    {l}
                  </button>
                ))}
                <button className="it" onClick={() => (d.setAvancada(true), close())}>
                  Selecione o período
                </button>
                <div className="hint-pop">O padrão abre três meses.</div>
              </div>
            )}
          </Popover>
          <button className="icon-btn" aria-label="Busca avançada" aria-pressed={d.avancada} onClick={() => d.setAvancada((v) => !v)} data-testid="dre-busca">
            <Funnel className="ic" />
          </button>
        </div>
      </div>
      <div className="fin-noprint">
        <FinTabs />
      </div>

      {d.avancada && (
        <div className="fin-busca reveal fin-noprint" data-testid="dre-busca-avancada">
          <ErroApoio
            consultas={[
              [d.centros, OQUE.centros],
              [d.categorias, OQUE.categorias],
            ]}
          />
          <div className="fgrid g4">
            <Field label="Loja">
              <Select
                value={d.rascunho.loja}
                onChange={(e) => d.setRascunho({ ...d.rascunho, loja: e.target.value })}
                options={[
                  { value: "", label: d.me.data?.loja_atual?.nome ?? "Loja atual" },
                  { value: "todas", label: "Todas as lojas" },
                ]}
                aria-label="Loja"
              />
            </Field>
            <Field label="Buscar por" hint={d.rascunho.buscarPor === "movimentacao" ? "Movimentação = data da baixa" : "Competência = mês a que o lançamento se refere"}>
              <Select
                value={d.rascunho.buscarPor}
                onChange={(e) => d.setRascunho({ ...d.rascunho, buscarPor: e.target.value as BuscaDRE["buscarPor"] })}
                options={[
                  { value: "movimentacao", label: "Data de movimentação" },
                  { value: "competencia", label: "Data de competência" },
                ]}
                aria-label="Buscar por"
              />
            </Field>
            <MesAno rotulo="Período inicial" valor={d.rascunho.de} onChange={(v) => d.setRascunho({ ...d.rascunho, de: v, ate: v > d.rascunho.ate ? v : d.rascunho.ate })} />
            <MesAno rotulo="Período final" valor={d.rascunho.ate} onChange={(v) => d.setRascunho({ ...d.rascunho, ate: v, de: v < d.rascunho.de ? v : d.rascunho.de })} />
            <Field label="Situação">
              <Select
                value={d.rascunho.situacao}
                onChange={(e) => d.setRascunho({ ...d.rascunho, situacao: e.target.value })}
                options={[
                  { value: "em_aberto", label: "Em aberto" },
                  { value: "em_atraso", label: "Em atraso" },
                  { value: "pago", label: "Pago" },
                ]}
                placeholder="Todas"
                aria-label="Situação"
              />
            </Field>
            <Field label="Centro de custo">
              <Select
                value={d.rascunho.centro}
                onChange={(e) => d.setRascunho({ ...d.rascunho, centro: e.target.value })}
                options={(d.centros.data ?? []).filter((c) => c.ativo).map((c) => ({ value: c.id, label: c.nome }))}
                placeholder="Todos"
                aria-label="Centro de custo"
              />
            </Field>
            <Field label="Categoria">
              <select value={d.rascunho.categoria} onChange={(e) => d.setRascunho({ ...d.rascunho, categoria: e.target.value })} aria-label="Categoria">
                <option value="">Todas</option>
                {d.catGrupos.map((g) => (
                  <optgroup key={g.id} label={g.nome}>
                    <option value={g.id}>Todo o grupo</option>
                    {(d.categorias.data ?? [])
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
                <input type="checkbox" checked={d.rascunho.transf} onChange={(e) => d.setRascunho({ ...d.rascunho, transf: e.target.checked })} /> Exibir transferências
              </span>
            </label>
          </div>
          <div className="acts">
            <button className="btn" onClick={() => d.aplicar(buscaDrePadrao())}>
              Limpar
            </button>
            <button className="btn primary" onClick={() => d.aplicar(d.rascunho)} data-testid="dre-buscar">
              Buscar
            </button>
          </div>
        </div>
      )}

      <div className="toolbar reveal fin-noprint">
        <span className="chip on">
          Loja <b>{d.loja}</b>
        </span>
        <span className="chip on">
          Buscar por <b>{d.busca.buscarPor === "movimentacao" ? "Data de movimentação" : "Data de competência"}</b>
        </span>
        {!d.busca.transf && <span className="chip on">Sem transferências</span>}
        {d.busca.situacao && (
          <span className="chip on">
            Situação <b>{{ em_aberto: "Em aberto", em_atraso: "Em atraso", pago: "Pago" }[d.busca.situacao]}</b>
          </span>
        )}
        <button className="chip" onClick={d.alternarTodos} data-testid="dre-expandir">
          {d.todosAbertos ? "Recolher tudo" : "Expandir tudo"}
        </button>
      </div>
      <p className="fin-print-cab">
        DRE gerencial · {d.loja} · {rotuloPeriodoDre(d.busca.de, d.busca.ate)} · por {d.busca.buscarPor === "movimentacao" ? "data de movimentação" : "data de competência"}
      </p>

      {d.dre.isLoading ? (
        <Spinner />
      ) : d.dre.error || !d.dre.data ? (
        <Empty title="Não foi possível montar a DRE" text={msgErroLeitura(d.dre.error)} />
      ) : (
        <div className="table-wrap matriz-dre reveal">
          <table aria-label="DRE gerencial" className="fin-dre" data-testid="dre-tabela">
            <thead>
              <tr>
                <th>Categoria</th>
                {d.dre.data.meses.map((m) => (
                  <th key={m.chave} className="r">
                    {m.rotulo}
                  </th>
                ))}
                <th className="r">Total</th>
              </tr>
            </thead>
            <tbody>
              {d.grupos.map(({ grupo, filhas }) => {
                const id = grupo.id ?? "";
                const aberto = d.abertos.has(id);
                return (
                  <Fragment key={id}>
                    <tr className={`g ${classeTipo(grupo.tipo)}${/^pró-labore(?:$|[ (])/i.test(grupo.nome) ? " fin-indicador-prolabore" : ""}`} data-testid={`dre-grupo-${grupo.nome}`}>
                      <td>
                        {filhas.length > 0 ? (
                          <button className="tg" onClick={() => d.alternar(id)} aria-expanded={aberto} aria-label={`${aberto ? "Recolher" : "Expandir"} ${grupo.nome}`}>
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
              {d.dre.data.fora_dre_total !== "0.00" && (
                <tr className="fora" title="Lançamentos de contas do plano que não estão em nenhuma categoria ativa da DRE">
                  <td>Fora da DRE</td>
                  {celulas(d.dre.data.fora_dre, d.dre.data.fora_dre_total, "Fora da DRE", { fora: true })}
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
      {d.celulaAberta && <DreLancamentos celula={d.celulaAberta} filtros={d.filtros} onClose={() => d.setCelulaAberta(null)} />}
    </>
  );
}
