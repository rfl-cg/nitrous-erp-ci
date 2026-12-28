import "./flex.css";
import { ApiError, type Schemas } from "@nitrous/api-client";
import { Check, Scales } from "@phosphor-icons/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { fmtMesAno, listaMeses } from "../../lib/datas";
import { msgErro, msgErroSimples, temErrosDeCampo } from "../../lib/erro";
import { brl, dataHoraBR } from "../../lib/format";
import { api, useCan } from "../../lib/session";
import { ErroCarregar, estadoDaLista } from "../../ui/ErroCarregar";
import { TabelaResponsiva } from "../../ui/ListaCartoes";
import { Empty, Field, Input, Modal, Select, Spinner, Switch, ThAcoes, useToast } from "../../ui/ui";

// CRM-G11: saldo flex do vendedor. Livro-razão do mês (zera na virada, horário de Brasília): verba do faturado, crédito por vender
// acima da tabela, consumo pelo desconto além do teto e ajustes do gestor. Quem fecha a conta é o servidor (`internal/flex`).

type Saldo = Schemas["FlexSaldo"];
type Config = Schemas["FlexConfig"];

const TIPOS: Record<string, string> = {
  verba_faturamento: "Verba do faturado",
  credito_acima_tabela: "Venda acima da tabela",
  consumo_desconto: "Desconto além do teto",
  ajuste_gestor: "Ajuste do gestor",
};

/** Últimos 6 meses (AAAA-MM), do mês corrente para trás. */
const ultimosMeses = (): { value: string; label: string }[] =>
  listaMeses(6).map((value) => ({ value, label: fmtMesAno(new Date(Number(value.slice(0, 4)), Number(value.slice(5, 7)) - 1, 1)) }));

const sinal = (v: string) => (Number(v) > 0 ? "pos" : Number(v) < 0 ? "neg" : "");

export function FlexPagina() {
  const can = useCan();
  const gerir = can("vendas.flex.gerir");
  const ver = can("vendas.flex.ver") || gerir;
  const cfg = useQuery({ queryKey: ["flex", "config"], queryFn: () => api.call(api.client.GET("/vendas-flex/config")) });
  const [quem, setQuem] = useState<string>("");
  const [ajustando, setAjustando] = useState<Saldo | null>(null);

  return (
    <div className="flex-pg" data-testid="flex-pagina">
      <div className="page-head reveal">
        <div>
          <div className="eyebrow">Vendas</div>
          <h1>Saldo flex</h1>
        </div>
      </div>
      <p className="muted flex-intro">
        Verba mensal do vendedor: uma parte do faturado e o excedente vendido acima do preço da tabela são creditados; o desconto além do teto é debitado do saldo, sem código do gerente enquanto houver saldo. O saldo é zerado na virada do mês.
      </p>
      {estadoDaLista(cfg, !cfg.data) === "carregando" && <Spinner />}
      {estadoDaLista(cfg, !cfg.data) === "erro" && <ErroCarregar q={cfg} oque="a configuração do saldo flex" />}
      {cfg.data && gerir && <Configurar cfg={cfg.data} />}
      {cfg.data && !cfg.data.ativo && !gerir && (
        <Empty icon={<Scales className="ic" />} title="O saldo flex está desativado" text="Quando a empresa ativar, o seu saldo do mês aparece aqui." />
      )}
      {cfg.data && (cfg.data.ativo || gerir) && (
        <>
          {ver && <Equipe quem={quem} onExtrato={setQuem} onAjustar={setAjustando} podeAjustar={gerir} />}
          <Extrato funcionario={quem} />
        </>
      )}
      <Ajuste saldo={ajustando} onClose={() => setAjustando(null)} />
    </div>
  );
}

function Configurar({ cfg }: { cfg: Config }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [f, setF] = useState(cfg);
  const [erro, setErro] = useState("");
  useEffect(() => setF(cfg), [cfg]);
  const sujo = f.ativo !== cfg.ativo || f.verba_pct !== cfg.verba_pct || f.credita_acima_tabela !== cfg.credita_acima_tabela || f.ajuste_max !== cfg.ajuste_max;
  const salvar = async () => {
    setErro("");
    try {
      await api.call(api.client.PUT("/vendas-flex/config", { body: f }));
      await qc.invalidateQueries({ queryKey: ["flex"] });
      toast("Configuração do saldo flex salva.");
    } catch (e) {
      setErro(msgErro(e, "Não foi possível salvar."));
    }
  };
  return (
    <section className="flex-card reveal" aria-label="Configuração do saldo flex" data-testid="flex-config">
      <div className="flex-cfg-linha">
        <div>
          <b>Saldo flex ativado</b>
          <small>Desativado, o desconto acima do teto exige o código do gerente.</small>
        </div>
        <Switch checked={f.ativo} onChange={(v) => setF({ ...f, ativo: v })} label="Saldo flex ativado" />
      </div>
      <div className="flex-cfg-linha">
        <div>
          <b>Creditar o excedente sobre a tabela</b>
          <small>Vendas acima do preço da tabela somam a diferença ao saldo do vendedor.</small>
        </div>
        <Switch checked={f.credita_acima_tabela} onChange={(v) => setF({ ...f, credita_acima_tabela: v })} label="Creditar o excedente sobre a tabela" />
      </div>
      <div className="flex-cfg-linha">
        <div>
          <b>Verba sobre o faturado (%)</b>
          <small>Percentual do total de cada venda do vendedor creditado no saldo do mês. Zero: apenas o crédito e os ajustes.</small>
        </div>
        <Field label="Verba (%)" className="flex-pct">
          <Input className="num flex-in" inputMode="decimal" value={f.verba_pct} onChange={(e) => setF({ ...f, verba_pct: e.target.value.replace(/[^\d,.]/g, "") })} aria-label="Verba sobre o faturado em %" />
        </Field>
      </div>
      <div className="flex-cfg-linha">
        <div>
          <b>Teto de cada ajuste do gestor (R$)</b>
          <small>Nenhum ajuste manual excede este valor, para mais ou para menos. Não é permitido ajustar o próprio saldo.</small>
        </div>
        <Field label="Teto (R$)" className="flex-pct">
          <Input className="num flex-in" inputMode="decimal" value={f.ajuste_max} onChange={(e) => setF({ ...f, ajuste_max: e.target.value.replace(/[^\d,.]/g, "") })} aria-label="Teto de cada ajuste do gestor em R$" data-testid="flex-ajuste-max" />
        </Field>
      </div>
      {erro && <div className="flex-erro" role="alert">{erro}</div>}
      <div className="flex-acoes">
        <button className="btn primary" onClick={salvar} disabled={!sujo} data-testid="flex-salvar">
          <Check className="ic" />
          Salvar
        </button>
      </div>
    </section>
  );
}

function Equipe({ quem, onExtrato, onAjustar, podeAjustar }: { quem: string; onExtrato: (id: string) => void; onAjustar: (s: Saldo) => void; podeAjustar: boolean }) {
  const lista = useQuery({ queryKey: ["flex", "saldos"], queryFn: () => api.call(api.client.GET("/vendas-flex/saldos")) });
  return (
    <section className="reveal" aria-label="Saldo da equipe" data-testid="flex-equipe">
      <h2 className="flex-sub">Equipe</h2>
      {estadoDaLista(lista, !lista.data) === "carregando" ? (
        <Spinner />
      ) : estadoDaLista(lista, !lista.data) === "erro" ? (
        <ErroCarregar q={lista} oque="o saldo da equipe" />
      ) : (
        <TabelaResponsiva className="table-wrap" rotulo="Saldo da equipe">
          <table>
            <thead>
              <tr>
                <th>Vendedor</th>
                <th className="r">Saldo do mês</th>
                <ThAcoes />
              </tr>
            </thead>
            <tbody>
              {(lista.data ?? []).map((s) => (
                <tr key={s.funcionario_id} className={quem === s.funcionario_id ? "sel" : undefined} data-testid="flex-linha-equipe">
                  <td>{s.nome}</td>
                  <td className={`r num flex-${sinal(s.saldo)}`}>{brl(s.saldo)}</td>
                  <td>
                    <div className="row-act">
                      <button className="btn ghost" onClick={() => onExtrato(s.funcionario_id)}>
                        Extrato
                      </button>
                      {podeAjustar && (
                        <button className="btn ghost" onClick={() => onAjustar(s)} data-testid="flex-ajustar">
                          Ajustar
                        </button>
                      )}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
    </section>
  );
}

function Extrato({ funcionario }: { funcionario: string }) {
  const [periodo, setPeriodo] = useState("");
  const q = useQuery({
    queryKey: ["flex", "extrato", funcionario, periodo],
    retry: false,
    queryFn: () => api.call(api.client.GET("/vendas-flex/extrato", { params: { query: { funcionario_id: funcionario || undefined, periodo: periodo || undefined, per_page: 100 } } })),
  });
  if (q.isPending) return <Spinner />;
  if (q.error) {
    return <Empty icon={<Scales className="ic" />} title="Sem saldo para mostrar" text="O seu usuário não tem cadastro de funcionário. A equipe aparece acima para quem tem permissão." />;
  }
  const { resumo, items } = q.data;
  return (
    <section className="reveal" aria-label="Extrato do saldo flex" data-testid="flex-extrato">
      <h2 className="flex-sub">Extrato de {resumo.nome}</h2>
      <div className="flex-resumo">
        <div className="flex-saldo">
          <small>Saldo do mês</small>
          <b className={`num flex-${sinal(resumo.saldo)}`} data-testid="flex-saldo">{brl(resumo.saldo)}</b>
        </div>
        <div>
          <small>Entradas</small>
          <b className="num">{brl(resumo.entradas)}</b>
        </div>
        <div>
          <small>Saídas</small>
          <b className="num">{brl(resumo.saidas)}</b>
        </div>
        <Field label="Mês" className="flex-mes">
          <Select
            value={periodo || resumo.periodo}
            onChange={(e) => setPeriodo(e.target.value)}
            options={ultimosMeses().map((m) => ({ value: m.value, label: m.label }))}
            aria-label="Mês do extrato"
          />
        </Field>
      </div>
      {items.length === 0 ? (
        <Empty title="Nenhum movimento neste mês" text="O saldo é zerado a cada mês." />
      ) : (
        <TabelaResponsiva className="table-wrap" rotulo="Movimentos do saldo flex">
          <table data-testid="flex-movimentos">
            <thead>
              <tr>
                <th>Data</th>
                <th>Tipo</th>
                <th>Referência</th>
                <th>Lançado por</th>
                <th className="r">Valor</th>
              </tr>
            </thead>
            <tbody>
              {items.map((m) => (
                <tr key={m.id}>
                  <td>{dataHoraBR(m.criado_em)}</td>
                  <td>{TIPOS[m.tipo] ?? m.tipo}</td>
                  <td>{m.descricao || "—"}</td>
                  <td>{m.por || "—"}</td>
                  <td className={`r num flex-${sinal(m.valor)}`}>{brl(m.valor)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </TabelaResponsiva>
      )}
    </section>
  );
}

function Ajuste({ saldo, onClose }: { saldo: Saldo | null; onClose: () => void }) {
  const qc = useQueryClient();
  const toast = useToast();
  const [valor, setValor] = useState("");
  const [motivo, setMotivo] = useState("");
  const [erros, setErros] = useState<Record<string, string>>({});
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    if (saldo) (setValor(""), setMotivo(""), setErros({}));
  }, [saldo]);
  const salvar = async () => {
    if (!saldo) return;
    setSalvando(true);
    try {
      const r = await api.call(api.client.POST("/vendas-flex/ajustes", { body: { funcionario_id: saldo.funcionario_id, valor, motivo } }));
      await qc.invalidateQueries({ queryKey: ["flex"] });
      toast(`Saldo de ${r.nome} ajustado: ${brl(r.saldo)}`);
      onClose();
    } catch (e) {
      if (e instanceof ApiError && temErrosDeCampo(e)) setErros(e.fields);
      else toast(msgErroSimples(e, "Não foi possível ajustar o saldo"), "erro");
    } finally {
      setSalvando(false);
    }
  };
  return (
    <Modal
      open={!!saldo}
      onClose={onClose}
      title={`Ajustar o saldo de ${saldo?.nome ?? ""}`}
      footer={
        <>
          <button className="btn ghost" onClick={onClose}>
            Cancelar
          </button>
          <button className="btn primary" onClick={salvar} disabled={salvando || !valor.trim() || motivo.trim().length < 3} data-testid="flex-confirmar-ajuste">
            <Check className="ic" />
            Ajustar
          </button>
        </>
      }
    >
      <p className="muted" style={{ marginTop: 0 }}>
        Saldo de agora: <b className="num">{brl(saldo?.saldo)}</b>. O ajuste é registrado no extrato com o seu nome e o motivo, e consta na auditoria. Use um valor negativo para reduzir o saldo.
      </p>
      <div className="fgrid">
        <Field label="Valor (R$)" error={erros.valor}>
          <Input className="num flex-in" inputMode="decimal" value={valor} onChange={(e) => setValor(e.target.value.replace(/[^\d,.-]/g, ""))} placeholder="50,00 ou -20,00" aria-label="Valor do ajuste" />
        </Field>
        <Field label="Motivo" error={erros.motivo} span={2}>
          <Input className="flex-in" value={motivo} maxLength={300} onChange={(e) => setMotivo(e.target.value)} placeholder="Ex.: bônus da meta de novembro" aria-label="Motivo do ajuste" />
        </Field>
      </div>
    </Modal>
  );
}
