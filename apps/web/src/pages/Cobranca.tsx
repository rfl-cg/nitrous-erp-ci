import { useLinhasComId } from "../lib/useLinhasComId";
import { msgErro } from "../lib/erro";
import { acaoDoConflito } from "../lib/versao-edicao";
import "./avisos.css";
import "./cobranca.css";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { Plus, Trash } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "../lib/session";
import { Field, Input, InputInteiro, Spinner, Switch, useToast } from "../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Head } from "./Configuracoes";
import { contagem } from "../lib/format";
import { SemSalvarNoCelular } from "./secoesNoCelular";

type Loja = { atualizado_em: string; loja_id: string; loja_nome: string; encargos_ativo: boolean; multa_pct: string; juros_mes_pct: string; carencia_dias: number; juros_teto_pct: string; regua_ativa: boolean };
type Passo = { dias: number; assunto: string; mensagem: string; ativo: boolean };

const passosIniciais = (data: Schemas["ConfigCobranca"]) => data.passos.length ? data.passos : data.sugestao;
const ordenarPassos = (passos: Passo[]) => [...passos].sort((a, b) => a.dias - b.dias);

const ate = (dias: number) => (dias < 0 ? `${contagem(-dias, "dia", "dias")} antes do vencimento` : dias === 0 ? "no dia do vencimento" : `${contagem(dias, "dia", "dias")} após o vencimento`);

/** Multa e juros de atraso por loja e a régua de lembretes (OE-17). Tudo vem desligado. */
export function Cobranca() {
  const idsPassos = useLinhasComId();
  const toast = useToast();
  const qc = useQueryClient();
  const consulta = useQuery({ queryKey: ["cobranca-config"], queryFn: () => api.call(api.client.GET("/financeiro/cobranca/config")) });
  const { data, isPending } = consulta;
  const [lojas, setLojas] = useState<Loja[]>([]);
  const [passos, setPassos] = useState<Passo[]>([]);
  const [base, setBase] = useState<Schemas["ConfigCobranca"]>();
  const [alterado, setAlterado] = useState(false);
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    if (!data || alterado) return;
    setLojas(data.lojas);
    setBase(data);
    setPassos(passosIniciais(data));
  }, [data, alterado]);

  const muda = (id: string, mod: Partial<Loja>) => {
    setAlterado(true);
    setLojas((l) => l.map((x) => (x.loja_id === id ? { ...x, ...mod } : x)));
  };
  const alterarPassos: typeof setPassos = (valor) => { setAlterado(true); setPassos(valor); };
  const mudaPasso = (i: number, mod: Partial<Passo>) => alterarPassos((l) => l.map((x, k) => (k === i ? { ...x, ...mod } : x)));

  async function salvar() {
    if (!base) return;
    setErro("");
    setSalvando(true);
    try {
      const lojasAlteradas = lojas
        .filter((loja) => JSON.stringify(loja) !== JSON.stringify(base.lojas.find((l) => l.loja_id === loja.loja_id)))
        .map(({ atualizado_em, loja_nome, ...loja }) => ({ ...loja, versao: atualizado_em }));
      const passosOrdenados = ordenarPassos(passos);
      // Na primeira ativação, a sugestão vira a régua da empresa.
      const ativaSugestao = !base.passos.length && lojasAlteradas.some((loja) => loja.regua_ativa
        && !base.lojas.find((l) => l.loja_id === loja.loja_id)?.regua_ativa);
      const regua = ativaSugestao || JSON.stringify(passosOrdenados) !== JSON.stringify(ordenarPassos(passosIniciais(base)))
        ? { versao: base.atualizado_em, passos: passosOrdenados }
        : undefined;
      if (lojasAlteradas.length || regua) {
        await api.call(api.client.PUT("/financeiro/cobranca/config", { body: { lojas: lojasAlteradas, regua } }));
      }
      await qc.invalidateQueries({ queryKey: ["cobranca-config"] });
      setAlterado(false);
      toast("Cobrança salva.");
    } catch (e) {
      const acao = acaoDoConflito(e, async () => {
        await qc.invalidateQueries({ queryKey: ["cobranca-config"] });
        setAlterado(false);
      });
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else setErro(msgErro(e, "Não foi possível salvar."));
    } finally {
      setSalvando(false);
    }
  }

  return (
    <div className="avisos-email cobranca-cfg">
      <Head titulo="Cobrança">
        <button className="btn primary" onClick={salvar} disabled={salvando || isPending} data-testid="salvar-cobranca">
          Salvar cobrança
        </button>
      </Head>
      <p className="muted avisos-intro">
        Defina, por loja, a multa e os juros de atraso (sugeridos ao baixar uma conta a receber vencida, e você pode editar) e se a régua de lembretes por e-mail está ativada. Os lembretes saem uma vez por conta e passo, e o cliente pode ser excluído da cobrança automática. Pelo WhatsApp os lembretes são enviados automaticamente quando o canal está ativo com «Lembretes de cobrança por WhatsApp» ativado em Canais de mensagem; sem isso, o envio é manual (link com a mensagem pronta).
      </p>
      {erro && (
        <div className="aviso-erro" role="alert">
          {erro}
        </div>
      )}
      <SemSalvarNoCelular sujo={alterado} />
      {isPending && <Spinner />}
      <AvisoAtualizar q={consulta} />
      {estadoDaLista(consulta, false) === "erro" && <ErroCarregar q={consulta} oque="a cobrança" />}
      {data && !data.envio_disponivel && <div className="aviso-erro">Não há servidor de e-mail configurado: a régua não consegue enviar. Veja Configurações › E-mails.</div>}
      {data &&
        lojas.map((l) => (
          <section key={l.loja_id} className="aviso-card reveal" aria-label={`Cobrança da loja ${l.loja_nome}`} data-testid="cobranca-loja">
            <div className="aviso-topo cobranca-loja-nome">
              <b>{l.loja_nome}</b>
            </div>
            <div className="aviso-corpo cobranca-corpo">
              <div className="toggle-row">
                <div>
                  <b>Multa e juros de atraso</b>
                  <small>Sugere os valores na baixa de conta a receber vencida desta loja.</small>
                </div>
                <Switch checked={l.encargos_ativo} onChange={(v) => muda(l.loja_id, { encargos_ativo: v })} label={`Ativar multa e juros da loja ${l.loja_nome}`} />
              </div>
              {l.encargos_ativo && (
                <div className="cobranca-campos">
                  <Field label="Multa (%)" hint="Uma vez, sobre o valor em atraso">
                    <Input inputMode="decimal" value={l.multa_pct} onChange={(e) => muda(l.loja_id, { multa_pct: e.target.value })} aria-label={`Multa % da loja ${l.loja_nome}`} />
                  </Field>
                  <Field label="Juros ao mês (%)" hint="Pro rata por dia (1/30 por dia)">
                    <Input inputMode="decimal" value={l.juros_mes_pct} onChange={(e) => muda(l.loja_id, { juros_mes_pct: e.target.value })} aria-label={`Juros % ao mês da loja ${l.loja_nome}`} />
                  </Field>
                  <Field label="Carência (dias)" hint="Período sem cobrança">
                    <InputInteiro min={0} max={60} vazio={0} value={l.carencia_dias} onChange={(n) => muda(l.loja_id, { carencia_dias: n ?? 0 })} aria-label={`Carência da loja ${l.loja_nome}`} />
                  </Field>
                  <Field label="Teto dos juros (%)" hint="Do valor da conta">
                    <Input inputMode="decimal" value={l.juros_teto_pct} onChange={(e) => muda(l.loja_id, { juros_teto_pct: e.target.value })} aria-label={`Teto dos juros da loja ${l.loja_nome}`} />
                  </Field>
                </div>
              )}
              <div className="toggle-row">
                <div>
                  <b>Régua de lembretes por e-mail</b>
                  <small>Envia ao cliente os passos abaixo, uma vez por conta a receber de {l.loja_nome}. Ao ativar, quem já está em atraso há até 45 dias recebe um lembrete (o do passo mais alto já alcançado); contas mais antigas não recebem.</small>
                </div>
                <Switch checked={l.regua_ativa} onChange={(v) => muda(l.loja_id, { regua_ativa: v })} label={`Ativar a régua da loja ${l.loja_nome}`} />
              </div>
            </div>
          </section>
        ))}
      {data && (
        <section className="aviso-card reveal" aria-label="Passos da régua">
          <div className="aviso-topo cobranca-loja-nome">
            <b>Passos da régua</b>
            <small className="muted">Dias em relação ao vencimento: negativo = antes; 7 = sete dias depois. Variáveis: {data.variaveis.join(" ")}</small>
          </div>
          <div className="aviso-corpo cobranca-corpo">
            {passos.map((p, i) => (
              <div className="cobranca-passo" key={idsPassos.chave(i)} data-testid="cobranca-passo">
                <div className="cobranca-passo-topo">
                  <Field label="Dias" hint={ate(p.dias)}>
                    <InputInteiro min={-60} max={365} vazio={0} value={p.dias} onChange={(n) => mudaPasso(i, { dias: n ?? 0 })} aria-label={`Dias do passo ${i + 1}`} />
                  </Field>
                  <Field label="Assunto">
                    <Input value={p.assunto} maxLength={200} onChange={(e) => mudaPasso(i, { assunto: e.target.value })} aria-label={`Assunto do passo ${i + 1}`} />
                  </Field>
                  <Switch checked={p.ativo} onChange={(v) => mudaPasso(i, { ativo: v })} label={`Passo ${i + 1} ativado`} />
                  <button className="btn ghost icon" onClick={() => alterarPassos(idsPassos.remover(passos, i))} aria-label={`Remover o passo ${i + 1}`}>
                    <Trash size={16} />
                  </button>
                </div>
                <Field label="Mensagem">
                  <textarea rows={4} value={p.mensagem} maxLength={4000} onChange={(e) => mudaPasso(i, { mensagem: e.target.value })} aria-label={`Mensagem do passo ${i + 1}`} />
                </Field>
              </div>
            ))}
            <div className="cobranca-acoes">
              <button className="btn" onClick={() => alterarPassos((l) => [...l, { dias: (l.at(-1)?.dias ?? 0) + 7, assunto: "Conta nº {numero} em atraso", mensagem: "Olá, {cliente}!\n\nA conta nº {numero}, de {valor}, venceu em {vencimento}.", ativo: true }])} disabled={passos.length >= 12}>
                <Plus size={16} /> Adicionar passo
              </button>
              <button className="btn ghost" onClick={() => alterarPassos(data.sugestao.length ? (data.sugestao as Passo[]) : passos)} hidden={!data.sugestao.length}>
                Usar a régua sugerida
              </button>
            </div>
          </div>
        </section>
      )}
    </div>
  );
}
