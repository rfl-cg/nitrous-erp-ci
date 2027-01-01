import { msgErro } from "../lib/erro";
import { acaoConflitoDeEdicao } from "../lib/versao-edicao";
import "./avisos.css";
import { ApiError } from "@nitrous/api-client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { api } from "../lib/session";
import { Field, InputInteiro, Spinner, Switch, useToast } from "../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Head } from "./Configuracoes";
import { SemSalvarNoCelular } from "./secoesNoCelular";

type Tipo = "pagar" | "receber" | "estoque" | "certificado";
type Aviso = { tipo: Tipo; ativo: boolean; antecedencia: number; destinatarios: string[] };

const textos: Record<Tipo, { titulo: string; texto: string }> = {
  pagar: { titulo: "Contas a pagar vencendo", texto: "Lista as contas a pagar em aberto que vencem nos próximos dias." },
  receber: { titulo: "Contas a receber vencendo", texto: "Lista as contas a receber em aberto que vencem nos próximos dias." },
  estoque: { titulo: "Estoque abaixo do mínimo", texto: "Lista os itens cujo saldo está abaixo do mínimo cadastrado, por loja." },
  certificado: { titulo: "Certificado A1 vencendo", texto: "Avisa quando o certificado digital de uma loja está próximo do vencimento." },
};

export function AvisosEmail() {
  const toast = useToast();
  const qc = useQueryClient();
  const [avisos, setAvisos] = useState<Aviso[]>([]);
  const [base, setBase] = useState<Aviso[]>([]);
  const consulta = useQuery({ refetchOnWindowFocus: JSON.stringify(avisos) === JSON.stringify(base), queryKey: ["avisos-email"], queryFn: () => api.call(api.client.GET("/config/avisos-email")) });
  const { data, isPending } = consulta;
  const [erro, setErro] = useState("");
  const [salvando, setSalvando] = useState(false);
  useEffect(() => {
    if (!data) return;
    const carregados = (data.avisos as Aviso[]).map((a) => ({
      ...a,
      destinatarios: a.destinatarios.filter((id) => data.usuarios.some((u) => u.id === id && u.tipos.includes(a.tipo))),
    }));
    setBase(carregados);
    setAvisos(carregados);
  }, [data]);

  const muda = (tipo: Tipo, mod: Partial<Aviso>) => setAvisos((l) => l.map((a) => (a.tipo === tipo ? { ...a, ...mod } : a)));
  const alterna = (a: Aviso, id: string) => muda(a.tipo, { destinatarios: a.destinatarios.includes(id) ? a.destinatarios.filter((x) => x !== id) : [...a.destinatarios, id] });

  async function salvar() {
    setErro("");
    setSalvando(true);
    try {
      await api.call(api.client.PUT("/config/avisos-email", { body: { avisos, versao: data?.atualizado_em } }));
      await qc.invalidateQueries({ queryKey: ["avisos-email"] });
      toast("Avisos salvos.");
    } catch (e) {
      if (e instanceof ApiError) {
        const acao = acaoConflitoDeEdicao(e);
        if (acao) {
          toast(e.message, "erro", acao);
          return;
        }
      }
      setErro(msgErro(e, "Não foi possível salvar."));
    } finally {
      setSalvando(false);
    }
  }

  return (
    <div className="avisos-email">
      <Head titulo="Avisos por e-mail">
        <button className="btn primary" onClick={salvar} disabled={salvando || isPending}>
          Salvar avisos
        </button>
      </Head>
      <p className="muted avisos-intro">Selecione os avisos que a empresa quer receber por e-mail e quem recebe cada um. Cada pessoa só recebe os itens das lojas a que tem acesso, e o mesmo item não é avisado duas vezes no mesmo dia.</p>
      {erro && (
        <div className="aviso-erro" role="alert">
          {erro}
        </div>
      )}
      <SemSalvarNoCelular sujo={JSON.stringify(avisos) !== JSON.stringify(base)} />
      {isPending && <Spinner />}
      <AvisoAtualizar q={consulta} />
      {estadoDaLista(consulta, false) === "erro" && <ErroCarregar q={consulta} oque="os avisos" />}
      {data &&
        avisos.map((a) => (
          <section key={a.tipo} className="aviso-card reveal" aria-label={textos[a.tipo].titulo}>
            <div className="toggle-row aviso-topo">
              <div>
                <b>{textos[a.tipo].titulo}</b>
                <small>{textos[a.tipo].texto}</small>
              </div>
              <Switch checked={a.ativo} onChange={(v) => muda(a.tipo, { ativo: v })} label={`Ativar o aviso de ${textos[a.tipo].titulo.toLowerCase()}`} />
            </div>
            {a.ativo && (
              <div className="aviso-corpo">
                {a.tipo !== "estoque" && (
                  <Field label="Avisar com antecedência de (dias)" className="aviso-dias">
                    <InputInteiro min={0} max={365} vazio={0} value={a.antecedencia} onChange={(n) => muda(a.tipo, { antecedencia: n ?? 0 })} />
                  </Field>
                )}
                <fieldset className="aviso-dest">
                  <legend>Destinatários</legend>
                  {data.usuarios.filter((u) => u.tipos.includes(a.tipo)).map((u) => (
                    <label key={u.id} className="ck">
                      <input type="checkbox" checked={a.destinatarios.includes(u.id)} onChange={() => alterna(a, u.id)} /> {u.nome} <small className="muted">{u.email}</small>
                    </label>
                  ))}
                </fieldset>
              </div>
            )}
          </section>
        ))}
    </div>
  );
}
