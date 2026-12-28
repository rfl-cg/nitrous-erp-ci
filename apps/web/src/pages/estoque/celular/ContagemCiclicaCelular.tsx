// Contagem cíclica no celular (CEL-12): cobertura por classe A/B/C, atrasados paginados com filtro de classe,
// sugeridos para a rodada, configuração em folha e «Aceitar e gerar a contagem».
import { ArrowsClockwise, CheckCircle, GearSix } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useId, useState } from "react";
import { capitalizar, comFeira, NOMES_DIA_SEMANA, ORDEM_ISO } from "../../../lib/datas";
import { msgErroSimples } from "../../../lib/erro";
import { dataHoraBR, inteiroDoTexto, plural } from "../../../lib/format";
import { virgula } from "../../../lib/numeros";
import { api, useCan } from "../../../lib/session";
import { RodapeTarefa } from "../../../ui/celular/Barra";
import { Folha } from "../../../ui/celular/Folha";
import { Secao } from "../../../ui/celular/Secao";
import { ErroCarregar, ErroOpcoes, estadoDaLista } from "../../../ui/ErroCarregar";
import { juntar, LinhaProduto } from "../../../ui/LinhaProduto";
import { Paginacao } from "../../../ui/Paginacao";
import { Button, InputInteiro, Spinner, Switch, useToast } from "../../../ui/ui";
import { useAcaoUnica } from "../../../ui/useAcaoUnica";
import "./estoque-celular.css";
import type { Schemas } from "@nitrous/api-client";

type Config = Schemas["CiclicaConfig"];

const MOTIVO: Record<string, string> = { saldo_negativo: "Saldo negativo", divergencia: "Divergiu na última contagem", curva: "Curva ABC" };
const CLASSE: Record<string, string> = { A: "s-ok", B: "s-wait", C: "s-draft" };
const DIAS = ORDEM_ISO.map((d) => capitalizar(comFeira(NOMES_DIA_SEMANA[d])));
const nomeDe = (i: { nome: string; variacao: string }) => (i.variacao ? `${i.nome} · ${i.variacao}` : i.nome);

export function ContagemCiclicaCelular({ loja }: { loja: string | undefined }) {
  const can = useCan();
  const nav = useNavigate();
  const qc = useQueryClient();
  const toast = useToast();
  const [ajustar, setAjustar] = useState(false);
  const [classe, setClasse] = useState<"" | "A" | "B" | "C">("");
  const [pagAtr, setPagAtr] = useState(1);

  const q = useQuery({
    queryKey: ["contagem-ciclica", loja],
    queryFn: () => api.call(api.client.GET("/contagens/ciclica", { params: { query: { loja_id: loja } } })),
    enabled: !!loja && can("estoque.contagens.ver"),
    staleTime: 5 * 60_000,
  });
  const cob = useQuery({
    queryKey: ["contagem-ciclica", "cobertura", loja],
    queryFn: () => api.call(api.client.GET("/contagens/ciclica/cobertura", { params: { query: { loja_id: loja } } })),
    enabled: !!loja && can("estoque.contagens.ver"),
    staleTime: 5 * 60_000,
  });
  const atr = useQuery({
    queryKey: ["contagem-ciclica", "atrasados", loja, classe, pagAtr],
    queryFn: () => api.call(api.client.GET("/contagens/ciclica/atrasados", { params: { query: { loja_id: loja, classe, page: pagAtr, per_page: 10 } } })),
    enabled: !!loja && can("estoque.contagens.ver") && (cob.data?.itens ?? 0) > 0,
    staleTime: 5 * 60_000,
  });

  const { executar: aceitar, ocupado: gerando } = useAcaoUnica(async () => {
    try {
      const c = await api.call(api.client.POST("/contagens/ciclica", { body: { loja_id: loja } }));
      toast(`Contagem nº ${c.numero} aberta com ${c.sugeridos.length} ${plural(c.sugeridos.length, "produto", "produtos")}`);
      void nav({ to: "/estoque/contagens/$id", params: { id: c.id } });
      void qc.invalidateQueries({ queryKey: ["contagens"] });
      void qc.invalidateQueries({ queryKey: ["contagens-cel"] });
      void qc.invalidateQueries({ queryKey: ["contagem-ciclica"] });
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível gerar a contagem agora."), "erro");
    }
  });

  if (!can("estoque.contagens.ver")) return null;
  const s = q.data;
  const gerir = can("estoque.contagens.gerir");

  return (
    <section className="cel-cartao est-cartao" data-testid="ciclica-painel" aria-label="Contagem cíclica">
      <div className="est-aviso-topo">
        <ArrowsClockwise aria-hidden="true" />
        <span>Contagem cíclica</span>
      </div>
      <p className="est-mudo">
        {!s
          ? "Consultando sugestão semanal…"
          : !s.config.ligado
            ? "Contagem cíclica desativada nesta loja. Ative para receber uma rodada semanal por Curva ABC."
            : s.contagem_aberta_id
              ? "Há uma contagem aberta nesta loja."
              : `${s.vencidos} ${s.vencidos === 1 ? "produto aguardando" : "produtos aguardando"} contagem`}
      </p>

      <div className="est-acoes-inline">
        {gerir && (
          <Button className="cel-bt" onClick={() => setAjustar(true)} data-testid="ciclica-ajustar">
            <GearSix aria-hidden="true" />
            {s?.config.ligado ? "Ajustar" : "Ativar"}
          </Button>
        )}
        {gerir && s?.config.ligado && !s.contagem_aberta_id && s.itens.length > 0 && (
          <Button className="cel-bt primary" carregando={gerando} onClick={() => void aceitar()} data-testid="ciclica-aceitar">
            <CheckCircle aria-hidden="true" />
            Aceitar e gerar a contagem
          </Button>
        )}
        {s?.contagem_aberta_id && (
          <Button className="cel-bt" onClick={() => void nav({ to: "/estoque/contagens/$id", params: { id: s.contagem_aberta_id! } })}>
            Abrir a contagem
          </Button>
        )}
      </div>

      {q.isLoading && <Spinner />}
      {estadoDaLista(q, false) === "erro" && <ErroCarregar q={q} oque="a contagem cíclica" />}
      {!q.isError && <ErroOpcoes q={cob} oque="a cobertura de contagem" />}

      {cob.data && cob.data.itens > 0 && (
        <div className="est-cob-lista" data-testid="ciclica-cobertura" role="group" aria-label="Cobertura de contagem">
          {cob.data.classes.map((k) => (
            <div className="est-cob-item" key={k.classe}>
              <div className="est-cob-topo">
                <strong>Classe {k.classe}</strong>
                <span className="est-mudo">a cada {k.dias} dias</span>
              </div>
              <div className="est-barra-prog" role="img" aria-label={`${k.pct}% da classe ${k.classe} contado no prazo`}>
                <i style={{ ["--p" as string]: Number(k.pct) / 100 }} />
              </div>
              <span className="est-mudo est-num">
                {virgula(k.pct)}% · {k.no_prazo} de {k.itens} no prazo
              </span>
            </div>
          ))}
        </div>
      )}

      {cob.data && cob.data.itens > 0 && (
        <div className="est-grupo" data-testid="ciclica-atrasados">
          <span className="est-rotulo">Atrasados</span>
          <div className="est-pilulas" role="group" aria-label="Classe dos atrasados">
            {(["", "A", "B", "C"] as const).map((cl) => (
              <button
                key={cl || "todas"}
                type="button"
                className={classe === cl ? "chip on" : "chip"}
                aria-pressed={classe === cl}
                onClick={() => {
                  setClasse(cl);
                  setPagAtr(1);
                }}
                data-testid={`ciclica-atrasados-${cl || "todas"}`}
              >
                {cl ? `Classe ${cl}` : "Todas"}
              </button>
            ))}
          </div>
          {estadoDaLista(atr, false) === "erro" && <ErroCarregar q={atr} oque="os atrasados" />}
          {atr.data && atr.data.items.length === 0 && (
            <p className="est-mudo" data-testid="ciclica-atrasados-vazia">
              Nenhum produto fora da frequência{classe ? ` na classe ${classe}` : ""}.
            </p>
          )}
          {atr.data && atr.data.items.length > 0 && (
            <ul className="lp-lista" aria-label="Produtos atrasados na contagem cíclica">
              {atr.data.items.map((i) => (
                <LinhaProduto
                  key={i.item_id}
                  foto={i.foto_id}
                  nome={nomeDe(i)}
                  secundaria={juntar(i.codigo, i.ultima_contagem ? `Última: ${dataHoraBR(i.ultima_contagem)}` : "Nunca contado")}
                  data-testid="ciclica-atrasado"
                  colunas={[
                    { titulo: "Classe", valor: <span className={`status ${CLASSE[i.classe]}`}>{i.classe}</span> },
                    {
                      titulo: "Atraso",
                      valor: i.dias_atraso == null ? "Nunca contado" : i.dias_atraso === 0 ? "Menos de 1 dia" : `${i.dias_atraso} ${i.dias_atraso === 1 ? "dia" : "dias"}`,
                    },
                  ]}
                />
              ))}
            </ul>
          )}
          {atr.data && <Paginacao pagina={pagAtr} total={atr.data.total} tamanho={10} paginar={setPagAtr} />}
        </div>
      )}

      {s?.config.ligado && !s.contagem_aberta_id && s.itens.length === 0 && (
        <p className="est-mudo" data-testid="ciclica-vazia">
          Nenhum produto com contagem pendente no momento.
        </p>
      )}

      {s && s.itens.length > 0 && (
        <Secao titulo={`Sugeridos (${s.itens.length})`}>
          <ul className="lp-lista" data-testid="ciclica-itens" aria-label="Produtos sugeridos para contagem cíclica">
            {s.itens.map((i) => (
              <LinhaProduto
                key={i.item_id}
                foto={i.foto_id}
                nome={nomeDe(i)}
                secundaria={juntar(i.codigo, i.localizacao, MOTIVO[i.motivo], i.ultima_contagem ? dataHoraBR(i.ultima_contagem) : "Nunca contado")}
                data-testid="ciclica-item"
                colunas={[{ titulo: "Classe", valor: <span className={`status ${CLASSE[i.classe]}`}>{i.classe}</span> }]}
              >
                {i.movimentou && (
                  <div className="est-selos">
                    <span className="status s-wait" data-testid="ciclica-movimentou">
                      Movimentado desde a contagem
                    </span>
                  </div>
                )}
              </LinhaProduto>
            ))}
          </ul>
        </Secao>
      )}

      {ajustar && s && <FolhaAjustarCiclica config={s.config} loja={loja} onClose={() => setAjustar(false)} />}
    </section>
  );
}

function FolhaAjustarCiclica({ config, loja: aoAbrir, onClose }: { config: Config; loja: string | undefined; onClose: () => void }) {
  const [loja] = useState(aoAbrir);
  const qc = useQueryClient();
  const toast = useToast();
  const [f, setF] = useState({
    ligado: config.ligado,
    a: String(config.freq_a_dias),
    b: String(config.freq_b_dias),
    c: String(config.freq_c_dias),
    d: String(config.divergencia_dias),
    t: String(config.tamanho_rodada),
    dia: String(config.dia_semana),
  });
  const idDia = useId();
  const idA = useId();
  const idB = useId();
  const idC = useId();
  const idD = useId();
  const idT = useId();
  const num = (v: string) => Number.parseInt(v, 10) || 0;

  const { executar: salvar, ocupado: salvando } = useAcaoUnica(async () => {
    try {
      await api.call(
        api.client.PUT("/contagens/ciclica/config", {
          body: {
            loja_id: loja,
            ligado: f.ligado,
            freq_a_dias: num(f.a),
            freq_b_dias: num(f.b),
            freq_c_dias: num(f.c),
            divergencia_dias: num(f.d),
            tamanho_rodada: num(f.t),
            dia_semana: num(f.dia),
          },
        }),
      );
      await qc.invalidateQueries({ queryKey: ["contagem-ciclica"] });
      toast("Contagem cíclica salva");
      onClose();
    } catch (e) {
      toast(msgErroSimples(e, "Não foi possível salvar agora."), "erro");
    }
  });

  return (
    <Folha
      aberta
      titulo="Contagem cíclica"
      onFechar={onClose}
      rodape={
        <RodapeTarefa
          secundaria={{ rotulo: "Cancelar", aoTocar: onClose }}
          acao={{ rotulo: "Salvar", carregando: salvando, aoTocar: salvar, testid: "ciclica-salvar" }}
        />
      }
    >
      <div className="est-filtros">
        <div className="est-cfg-row">
          <div className="est-cfg-tx">
            <strong>Sugerir uma contagem por semana nesta loja</strong>
          </div>
          <Switch checked={f.ligado} onChange={(v) => setF({ ...f, ligado: v })} label="Contagem cíclica ativada" />
        </div>
        <div className="est-campo">
          <label htmlFor={idDia}>Dia do aviso semanal</label>
          <select id={idDia} value={f.dia} onChange={(e) => setF({ ...f, dia: e.target.value })} data-testid="ciclica-dia">
            {DIAS.map((d, i) => (
              <option key={d} value={i + 1}>
                {d}
              </option>
            ))}
          </select>
        </div>
        <div className="est-par">
          <div className="est-campo">
            <label htmlFor={idA}>Classe A (dias)</label>
            <InputInteiro id={idA} min={1} max={730} value={inteiroDoTexto(f.a)} onChange={(n) => setF({ ...f, a: n === null ? "" : String(n) })} data-testid="ciclica-freq-a" />
          </div>
          <div className="est-campo">
            <label htmlFor={idB}>Classe B (dias)</label>
            <InputInteiro id={idB} min={1} max={730} value={inteiroDoTexto(f.b)} onChange={(n) => setF({ ...f, b: n === null ? "" : String(n) })} data-testid="ciclica-freq-b" />
          </div>
          <div className="est-campo">
            <label htmlFor={idC}>Classe C (dias)</label>
            <InputInteiro id={idC} min={1} max={730} value={inteiroDoTexto(f.c)} onChange={(n) => setF({ ...f, c: n === null ? "" : String(n) })} data-testid="ciclica-freq-c" />
          </div>
          <div className="est-campo">
            <label htmlFor={idD}>Divergência/negativo (dias)</label>
            <InputInteiro id={idD} min={1} max={730} value={inteiroDoTexto(f.d)} onChange={(n) => setF({ ...f, d: n === null ? "" : String(n) })} data-testid="ciclica-freq-d" />
          </div>
        </div>
        <div className="est-campo">
          <label htmlFor={idT}>Produtos por rodada (até 200)</label>
          <InputInteiro id={idT} min={1} max={200} value={inteiroDoTexto(f.t)} onChange={(n) => setF({ ...f, t: n === null ? "" : String(n) })} data-testid="ciclica-tamanho" />
        </div>
        <p className="est-mudo">Nada é contado automaticamente: a sugestão só se torna contagem quando aceita, e o estoque é ajustado apenas no fechamento.</p>
      </div>
    </Folha>
  );
}
