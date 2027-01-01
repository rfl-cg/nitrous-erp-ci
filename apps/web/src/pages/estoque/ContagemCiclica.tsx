import { CelulaProduto } from "../../ui/LinhaProduto";
import { type Schemas } from "@nitrous/api-client";
import { ArrowsClockwise, CheckCircle, GearSix } from "@phosphor-icons/react";
import { Link } from "@tanstack/react-router";
import { dataHoraBR, inteiroDoTexto } from "../../lib/format";
import { useCan } from "../../lib/session";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Paginacao } from "../../ui/Paginacao";
import { Field, InputInteiro, Modal, Spinner, Switch } from "../../ui/ui";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../../ui/ErroCarregar";
import { virgula } from "../../lib/numeros";
import { CLASSE_CICLICA, DIAS_CICLICA, MOTIVO_CICLICA, nomeItem, useAjustarCiclica, useContagemCiclica } from "./contagensRegras";

// Estoque › Contagens › Contagem cíclica (EST-01): em vez de parar a loja para o balanço, o sistema sugere uma rodada pequena por semana
// (Curva ABC por frequência, divergência anterior e saldo negativo). Aceitar abre uma contagem comum: leitor, contagem cega e ajuste são os de lá.

export function ContagemCiclicaPainel({ loja }: { loja: string | undefined }) {
  const can = useCan();
  const { q, cob, atr, classe, setClasse, pagAtr, setPagAtr, aceitar, gerando } = useContagemCiclica(loja);
  const ajuste = useAjustarCiclica();
  if (!can("estoque.contagens.ver")) return null;
  const s = q.data;
  const gerir = can("estoque.contagens.gerir");

  return (
    <section className="cc-painel reveal" data-testid="ciclica-painel" aria-label="Contagem cíclica">
      <div className="cc-topo">
        <div>
          <b><ArrowsClockwise className="ic" /> Contagem cíclica</b>
          <small className="muted">{!s ? "" : !s.config.ligado ? " · desativada" : s.contagem_aberta_id ? " · há uma contagem aberta" : ` · ${s.vencidos} ${s.vencidos === 1 ? "produto devendo" : "produtos devendo"} contagem`}</small>
        </div>
        <div className="cc-acoes">
          {gerir && <button className="btn" onClick={() => s && ajuste.abrir(s.config, loja)} data-testid="ciclica-ajustar"><GearSix className="ic" />{s?.config.ligado ? "Ajustar" : "Ativar"}</button>}
          {gerir && s?.config.ligado && !s.contagem_aberta_id && s.itens.length > 0 && (
            <button className="btn primary" onClick={() => void aceitar()} disabled={gerando} data-testid="ciclica-aceitar"><CheckCircle className="ic" />Aceitar e gerar a contagem</button>
          )}
        </div>
      </div>
      {q.isLoading && <Spinner />}
      {estadoDaLista(q, false) === "erro" && <ErroCarregar q={q} oque="a contagem cíclica" />}
      {!q.isError && <ErroOpcoes q={cob} oque="a cobertura de contagem" />}
      {cob.data && cob.data.itens > 0 && (
        <div className="cc-cob" data-testid="ciclica-cobertura" role="group" aria-label="Cobertura de contagem">
          {cob.data.classes.map((k) => (
            <div className="cc-cob-i" key={k.classe}>
              <div className="cc-cob-t"><b>Classe {k.classe}</b><span className="muted">a cada {k.dias} dias</span></div>
              <div className="cc-barra" role="img" aria-label={`${k.pct}% da classe ${k.classe} contado no prazo`}><i style={{ ["--p" as string]: Number(k.pct) / 100 }} /></div>
              <div className="cc-cob-n num">{virgula(k.pct)}% <small className="muted">· {k.no_prazo} de {k.itens} no prazo</small></div>
            </div>
          ))}
        </div>
      )}
      {cob.data && cob.data.itens > 0 && (
        <div className="cc-atr" data-testid="ciclica-atrasados">
          <div className="cc-atr-topo">
            <b>Atrasados</b>
            <div className="cc-filtro" role="group" aria-label="Classe dos atrasados">
              {(["", "A", "B", "C"] as const).map((k) => (
                <button key={k || "todas"} type="button" className={`btn${classe === k ? " primary" : ""}`} aria-pressed={classe === k} onClick={() => { setClasse(k); setPagAtr(1); }} data-testid={`ciclica-atrasados-${k || "todas"}`}>{k ? `Classe ${k}` : "Todas"}</button>
              ))}
            </div>
          </div>
          {estadoDaLista(atr, false) === "erro" && <ErroCarregar q={atr} oque="os atrasados" />}
          {atr.data && atr.data.items.length === 0 && <p className="muted cc-txt" data-testid="ciclica-atrasados-vazia">Nenhum produto fora da frequência{classe ? ` na classe ${classe}` : ""}.</p>}
          {atr.data && atr.data.items.length > 0 && (
            <TabelaResponsiva rotulo="Atrasados"
              className="table-wrap"
              colunas={[{ id: "p", label: "Produto", prioridade: 1, principal: true }, { id: "c", label: "Classe", prioridade: 1 }, { id: "u", label: "Última contagem", prioridade: 1 }, { id: "a", label: "Atraso", prioridade: 1 }]}
            >
              <table>
                <thead><tr><th>Produto</th><th>Classe</th><th>Última contagem</th><th>Atraso</th></tr></thead>
                <tbody>
                  {atr.data.items.map((i) => (
                    <tr key={i.item_id} data-testid="ciclica-atrasado">
                      <td><CelulaProduto foto={i.foto_id}><b>{nomeItem(i)}</b>{i.codigo && <small className="muted"> · {i.codigo}</small>}</CelulaProduto></td>
                      <td><span className={`status ${CLASSE_CICLICA[i.classe]}`}>{i.classe}</span></td>
                      <td>{i.ultima_contagem ? dataHoraBR(i.ultima_contagem) : "Nunca"}</td>
                      <td className="num">{i.dias_atraso == null ? "Nunca contado" : i.dias_atraso === 0 ? "Menos de 1 dia" : `${i.dias_atraso} ${i.dias_atraso === 1 ? "dia" : "dias"}`}<small className="muted"> · a cada {i.dias}</small></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </TabelaResponsiva>
          )}
          {atr.data && <Paginacao pagina={pagAtr} total={atr.data.total} tamanho={10} paginar={setPagAtr} />}
        </div>
      )}
      {s && !s.config.ligado && <p className="muted cc-txt">Para não interromper a loja com o balanço, o sistema sugere semanalmente uma contagem reduzida: produtos da classe A da Curva ABC todo mês, B a cada trimestre e C a cada semestre, além dos que divergiram e dos de saldo negativo.</p>}
      {s?.contagem_aberta_id && <p className="cc-txt">Conclua a contagem aberta para gerar a próxima rodada. <Link to="/estoque/contagens/$id" params={{ id: s.contagem_aberta_id }}>Abrir a contagem</Link></p>}
      {s?.config.ligado && !s.contagem_aberta_id && s.itens.length === 0 && <p className="muted cc-txt" data-testid="ciclica-vazia">Nenhum produto com contagem pendente no momento.</p>}
      {s && s.itens.length > 0 && (
        <TabelaResponsiva rotulo="Contagem cíclica"
          className="table-wrap"
          colunas={[{ id: "p", label: "Produto", prioridade: 1, principal: true }, { id: "c", label: "Classe", prioridade: 1 }, { id: "m", label: "Motivo", prioridade: 1 }, { id: "u", label: "Última contagem", prioridade: 2 }]}
        >
          <table data-testid="ciclica-itens">
            <thead><tr><th>Produto</th><th>Classe</th><th>Motivo</th><th>Última contagem</th></tr></thead>
            <tbody>
              {s.itens.map((i) => (
                <tr key={i.item_id} data-testid="ciclica-item">
                  <td><CelulaProduto foto={i.foto_id}><b>{nomeItem(i)}</b>{i.codigo && <small className="muted"> · {i.codigo}</small>}{i.localizacao && <small className="muted" data-testid="localizacao"> · {i.localizacao}</small>}</CelulaProduto></td>
                  <td><span className={`status ${CLASSE_CICLICA[i.classe]}`}>{i.classe}</span></td>
                  <td>{MOTIVO_CICLICA[i.motivo]}</td>
                  <td>{i.ultima_contagem ? dataHoraBR(i.ultima_contagem) : "Nunca"}{i.movimentou && <> <span className="status s-wait" data-testid="ciclica-movimentou">Movimentado desde a contagem</span></>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
      {ajuste.f && <AjustarCiclica ajuste={ajuste} f={ajuste.f} />}
    </section>
  );
}

function AjustarCiclica({ ajuste: { setF, salvar, salvando, fechar: onClose }, f }: { ajuste: ReturnType<typeof useAjustarCiclica>; f: NonNullable<ReturnType<typeof useAjustarCiclica>["f"]> }) {
  const campo = (rotulo: string, chave: "a" | "b" | "c" | "d" | "t", hint: string, teste: string) => (
    <Field label={rotulo} hint={hint}>
      <InputInteiro min={1} max={chave === "t" ? 200 : 730} value={inteiroDoTexto(f[chave])} onChange={(n) => setF({ ...f, [chave]: n === null ? "" : String(n) })} data-testid={teste} />
    </Field>
  );
  return (
    <Modal
      open
      onClose={onClose}
      title="Contagem cíclica"
      footer={<><button className="btn ghost" onClick={onClose}>Cancelar</button><button className="btn primary" disabled={salvando} onClick={() => void salvar()} data-testid="ciclica-salvar">Salvar</button></>}
    >
      <div className="cc-liga">
        <span>Sugerir uma contagem por semana nesta loja</span>
        <Switch checked={f.ligado} onChange={(v) => setF({ ...f, ligado: v })} label="Contagem cíclica ativada" />
      </div>
      <div className="fgrid">
        <Field label="Dia do aviso semanal" hint="A rodada é avisada a partir deste dia da semana">
          <select value={f.dia} onChange={(e) => setF({ ...f, dia: e.target.value })} data-testid="ciclica-dia">
            {DIAS_CICLICA.map((d, i) => <option key={d} value={i + 1}>{d}</option>)}
          </select>
        </Field>
        {campo("Classe A, a cada (dias)", "a", "Padrão 30", "ciclica-freq-a")}
        {campo("Classe B, a cada (dias)", "b", "Padrão 90", "ciclica-freq-b")}
        {campo("Classe C, a cada (dias)", "c", "Padrão 180. Vale também para produto sem venda.", "ciclica-freq-c")}
        {campo("Divergência ou saldo negativo, novamente após (dias)", "d", "Padrão 14", "ciclica-freq-d")}
        {campo("Produtos por rodada", "t", "Até 200", "ciclica-tamanho")}
      </div>
      <p className="muted" style={{ marginBottom: 0 }}>Nada é contado automaticamente: a sugestão só se torna contagem quando aceita, e o estoque é ajustado apenas no fechamento da contagem.</p>
    </Modal>
  );
}

export function RodadaCiclica({ sugeridos }: { sugeridos: Schemas["ContagemSugerido"][] }) {
  if (sugeridos.length === 0) return null;
  const faltam = sugeridos.filter((s) => !s.contado).length;
  return (
    <section className="cc-painel reveal" data-testid="ciclica-rodada">
      <div className="cc-topo"><b><ArrowsClockwise className="ic" /> Rodada cíclica</b><small className="muted"> · {sugeridos.length - faltam} de {sugeridos.length} contados</small></div>
      <TabelaResponsiva rotulo="Rodada cíclica"
        className="table-wrap"
        colunas={[{ id: "p", label: "Produto", prioridade: 1, principal: true }, { id: "c", label: "Classe", prioridade: 1 }, { id: "m", label: "Motivo", prioridade: 2 }, { id: "s", label: "Situação", prioridade: 1 }]}
      >
        <table>
          <thead><tr><th>Produto</th><th>Classe</th><th>Motivo</th><th>Situação</th></tr></thead>
          <tbody>
            {sugeridos.map((s) => (
              <tr key={s.item_id} data-testid="ciclica-rodada-item">
                <td><CelulaProduto foto={s.foto_id}><b>{nomeItem(s)}</b>{s.localizacao && <small className="muted"> · {s.localizacao}</small>}</CelulaProduto></td>
                <td><span className={`status ${CLASSE_CICLICA[s.classe]}`}>{s.classe}</span></td>
                <td>{MOTIVO_CICLICA[s.motivo]}</td>
                <td>{s.contado ? "Contado" : "Pendente de contagem"}{s.movimentou && <> <span className="status s-wait" data-testid="ciclica-rodada-movimentou">Movimentado desde a contagem</span></>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </TabelaResponsiva>
    </section>
  );
}
