import { msgErro } from "../lib/erro";
import { useLojas } from "../lib/listas-apoio";
import { acaoDoConflito } from "../lib/versao-edicao";
import "./avisos.css";
import "./satisfacao.css";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "../lib/session";
import { Field, InputInteiro, Spinner, Switch, useToast } from "../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Head } from "./Configuracoes";
import { SemSalvarNoCelular } from "./secoesNoCelular";

type Config = Schemas["ConfigSatisfacao"];
type Form = { ativo: boolean; dias_apos: number; validade_dias: number; lojas: string[] };

const doConfig = (c: Config): Form => ({ ativo: c.ativo, dias_apos: c.dias_apos, validade_dias: c.validade_dias, lojas: c.lojas });

/** NPS-01: pesquisa de satisfação pós-venda (Configurações › Satisfação). Vem desligada. */
export function Satisfacao() {
  const toast = useToast();
  const qc = useQueryClient();
  const consulta = useQuery({ queryKey: ["satisfacao-config"], queryFn: () => api.call(api.client.GET("/vendas/satisfacao/config")) });
  const { data, isPending } = consulta;
  const lojas = useLojas();
  const [f, setF] = useState<Form | null>(null);
  const [alterado, setAlterado] = useState(false);
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    if (data && !alterado) setF(doConfig(data));
  }, [data, alterado]);
  const muda = (m: Partial<Form>) => { setAlterado(true); setF((x) => (x ? { ...x, ...m } : x)); };
  const alternaLoja = (id: string) => muda({ lojas: f?.lojas.includes(id) ? f.lojas.filter((x) => x !== id) : [...(f?.lojas ?? []), id] });

  async function salvar() {
    if (!f || !data) return;
    setErro("");
    setSalvando(true);
    try {
      await api.call(api.client.PUT("/vendas/satisfacao/config", { body: { ...f, versao: data.atualizado_em } }));
      await qc.invalidateQueries({ queryKey: ["satisfacao-config"] });
      setAlterado(false);
      toast("Pesquisa de satisfação salva.");
    } catch (e) {
      const acao = acaoDoConflito(e, async () => {
        await qc.invalidateQueries({ queryKey: ["satisfacao-config"] });
        setAlterado(false);
      });
      if (acao && e instanceof ApiError) toast(e.message, "erro", acao);
      else setErro(msgErro(e, "Não foi possível salvar."));
    } finally {
      setSalvando(false);
    }
  }

  return (
    <div className="avisos-email satisfacao-cfg">
      <Head titulo="Satisfação pós-venda">
        <button className="btn primary" onClick={salvar} disabled={salvando || isPending || !f} data-testid="salvar-satisfacao">
          Salvar
        </button>
      </Head>
      <p className="muted avisos-intro">
        Alguns dias depois de a venda ser entregue ou paga, o cliente que aceita receber e-mails recebe um link com uma pergunta (de 0 a 10) e um campo de comentário. O resultado (nota média e NPS por período, loja e vendedor) fica em Relatórios › Vendas › Satisfação (NPS) e no Painel. Nota de 0 a 6 gera um aviso no sino de quem gerencia. Cada cliente recebe no máximo uma pesquisa a cada 30 dias, e quem solicitou não receber e-mails não é incluído.
      </p>
      {erro && <div className="aviso-erro" role="alert">{erro}</div>}
      <SemSalvarNoCelular sujo={alterado} />
      {isPending && <Spinner />}
      <AvisoAtualizar q={consulta} />
      {estadoDaLista(consulta, false) === "erro" && <ErroCarregar q={consulta} oque="a configuração" />}
      {data && !data.envio_disponivel && <div className="aviso-erro">Não há servidor de e-mail configurado: a pesquisa não consegue enviar. Consulte Configurações › E-mails.</div>}
      {f && (
        <section className="aviso-card reveal" aria-label="Pesquisa de satisfação">
          <div className="aviso-corpo satisfacao-corpo">
            <div className="toggle-row">
              <div>
                <b>Enviar a pesquisa por e-mail</b>
                <small>Desativada por padrão. Ao ativar, são incluídas apenas as vendas com data de envio nos últimos 7 dias; vendas anteriores não recebem.</small>
              </div>
              <Switch checked={f.ativo} onChange={(v) => muda({ ativo: v })} label="Ativar a pesquisa de satisfação" />
            </div>
            <div className="satisfacao-campos">
              <Field label="Dias depois da venda" hint="Contados da entrega ou do pagamento (o que vier primeiro)">
                <InputInteiro min={1} max={60} vazio={1} value={f.dias_apos} onChange={(n) => muda({ dias_apos: n ?? 1 })} aria-label="Dias depois da venda" data-testid="satisfacao-dias" />
              </Field>
              <Field label="Validade do link (dias)" hint="Após esse prazo, o link deixa de aceitar respostas">
                <InputInteiro min={7} max={90} vazio={7} value={f.validade_dias} onChange={(n) => muda({ validade_dias: n ?? 7 })} aria-label="Validade do link em dias" data-testid="satisfacao-validade" />
              </Field>
            </div>
            <fieldset className="aviso-dest">
              <legend>Lojas que enviam a pesquisa</legend>
              <small className="muted">{f.lojas.length ? "Apenas as lojas selecionadas enviam." : "Nenhuma selecionada: todas as lojas enviam."}</small>
              {estadoDaLista(lojas, false) === "erro" && <ErroCarregar q={lojas} oque="as lojas" />}
              {(lojas.data ?? []).map((l) => (
                <label key={l.id} className="ck">
                  <input type="checkbox" checked={f.lojas.includes(l.id)} onChange={() => alternaLoja(l.id)} />
                  {l.nome}
                </label>
              ))}
            </fieldset>
          </div>
        </section>
      )}
    </div>
  );
}
