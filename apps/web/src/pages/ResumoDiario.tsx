// IA-03: configuração do resumo diário (Configurações › Resumo diário). Números do sistema, texto da IA; cada pessoa vê só o que a permissão libera.
import { msgErro } from "../lib/erro";
import "./resumo-diario.css";
import { Sparkle } from "@phosphor-icons/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import type { Schemas } from "@nitrous/api-client";
import { api } from "../lib/session";
import { Field, Input, Spinner, Switch, useToast } from "../ui/ui";
import { AvisoAtualizar, ErroCarregar, estadoDaLista } from "../ui/ErroCarregar";
import { Head } from "./Configuracoes";
import { usdDeMicro } from "../lib/numeros";
import { NOMES_DIA_SEMANA, NOMES_DIA_SEMANA_CURTO, ORDEM_ISO, capitalizar } from "../lib/datas";
import { SemSalvarNoCelular, usePerguntaNoCelular } from "./secoesNoCelular";

type Config = Schemas["IAResumoConfig"];
const USO_KEY = ["ia-uso"] as const; // a mesma chave do painel do Assistente: o gasto é um só
const podeReceber = (usuarios: { id: string; pode_receber: boolean }[], id: string) => usuarios.some((u) => u.id === id && u.pode_receber);
// n = dia ISO que a API guarda (1 = segunda … 7 = domingo).
const DIAS = ORDEM_ISO.map((d, i) => ({ n: i + 1, curto: capitalizar(NOMES_DIA_SEMANA_CURTO[d]), nome: NOMES_DIA_SEMANA[d] }));

export function ResumoDiario() {
  const toast = useToast();
  const qc = useQueryClient();
  const consulta = useQuery({ queryKey: ["ia-resumo-config"], queryFn: () => api.call(api.client.GET("/ia/resumo/config")) });
  const { data, isPending } = consulta;
  // erro-silencioso: só o gasto de IA de hoje no cartão; sem ele aparece «—» (nunca um zero falso) e o resumo se configura igual
  const uso = useQuery({ queryKey: USO_KEY, queryFn: () => api.call(api.client.GET("/ia/uso")), retry: false });
  const [cfg, setCfg] = useState<Config | null>(null);
  const [erro, setErro] = useState("");
  const envio = usePerguntaNoCelular();
  // quem deixou de poder receber não tem caixa para desmarcar e travaria o «Salvar»: sai da lista ao abrir (e a tela diz quem saiu)
  useEffect(() => {
    if (data) setCfg({ ativo: data.ativo, hora: data.hora, dias_semana: data.dias_semana, tipos: data.tipos, sino: data.sino, email: data.email, destinatarios: data.destinatarios.filter((id) => podeReceber(data.usuarios, id)) });
  }, [data]);
  const muda = (m: Partial<Config>) => setCfg((c) => (c ? { ...c, ...m } : c));
  const alterna = <T,>(l: T[], v: T) => (l.includes(v) ? l.filter((x) => x !== v) : [...l, v]);

  const salvar = useMutation({
    mutationFn: (c: Config) => api.call(api.client.PUT("/ia/resumo/config", { body: c })),
    onSuccess: async () => { setErro(""); await qc.invalidateQueries({ queryKey: ["ia-resumo-config"] }); toast("Resumo diário salvo."); },
    onError: (e) => setErro(msgErro(e, "Não foi possível salvar.")),
  });
  const previa = useMutation({
    mutationFn: () => api.call(api.client.POST("/ia/resumo/previa")),
    onSuccess: async () => {
      setErro("");
      await qc.invalidateQueries({ queryKey: ["notificacoes"] });
      await qc.invalidateQueries({ queryKey: ["ia-resumo"] });
      await qc.invalidateQueries({ queryKey: USO_KEY });
      toast("Prévia enviada: veja no sino" + (cfg?.email ? " e no seu e-mail." : "."));
    },
    onError: (e) => setErro(msgErro(e, "Não foi possível gerar a prévia.")),
  });

  const fora = data?.destinatarios.filter((id) => !podeReceber(data.usuarios, id)) ?? [];
  const sairam = data?.usuarios.filter((u) => fora.includes(u.id)).map((u) => u.nome) ?? [];
  const desativados = fora.length - sairam.length; // a lista de usuários só traz os ativos
  if (desativados) sairam.push(desativados === 1 ? "um usuário desativado" : `${desativados} usuários desativados`);

  const salvo = data && { ativo: data.ativo, hora: data.hora, dias_semana: data.dias_semana, tipos: data.tipos, sino: data.sino, email: data.email, destinatarios: data.destinatarios.filter((id) => podeReceber(data.usuarios, id)) };
  const enviarPrevia = async () => {
    if (await envio.perguntar("Enviar uma prévia agora?", cfg?.email ? "A prévia vai para o seu sino e para o seu e-mail." : "A prévia vai para o seu sino.", "Enviar prévia")) previa.mutate();
  };

  return (
    <div className="resumo-diario">
      <Head titulo="Resumo diário">
        <button type="button" className="btn" onClick={enviarPrevia} disabled={previa.isPending || isPending} data-testid="resumo-previa">
          <Sparkle className="ic" /> Enviar uma prévia agora para mim
        </button>
        <button type="button" className="btn primary" onClick={() => cfg && salvar.mutate(cfg)} disabled={salvar.isPending || !cfg}>Salvar</button>
      </Head>
      <p className="muted rd-intro">Todo dia, no horário definido, cada pessoa recebe no sino (e, se ativado, por e-mail) um resumo dos itens que exigem atenção. Os números vêm do sistema; a IA apenas redige o texto. Cada pessoa vê apenas o que a permissão e as lojas dela permitem.</p>
      {erro && <div className="rd-erro" role="alert">{erro}</div>}
      {envio.node}
      <SemSalvarNoCelular sujo={!!cfg && !!salvo && JSON.stringify(cfg) !== JSON.stringify(salvo)} />
      {isPending && <Spinner />}
      <AvisoAtualizar q={consulta} />
      {estadoDaLista(consulta, false) === "erro" && <ErroCarregar q={consulta} oque="a configuração" />}
      {data && cfg && (
        <>
          <section className="rd-card" aria-label="Envio do resumo">
            <div className="toggle-row">
              <div><b>Enviar o resumo todos os dias</b><small>Gerado pela IA da DeepSeek; custo estimado de poucos centavos de dólar por dia e por empresa. Sem IA (ou com o teto atingido), é gerado com frases fixas.</small></div>
              <Switch checked={cfg.ativo} onChange={(v) => muda({ ativo: v })} label="Enviar o resumo diário" />
            </div>
            <div className="rd-linha">
              <Field label="Horário (Brasília)" className="rd-hora">
                <Input type="time" value={cfg.hora} onChange={(e) => muda({ hora: e.target.value || "07:30" })} />
              </Field>
              <fieldset className="rd-dias">
                <legend>Dias</legend>
                <div className="rd-chips">
                  {DIAS.map((d) => (
                    <button key={d.n} type="button" className="rd-chip" aria-pressed={cfg.dias_semana.includes(d.n)} aria-label={d.nome} onClick={() => muda({ dias_semana: alterna(cfg.dias_semana, d.n).sort() })}>{d.curto}</button>
                  ))}
                </div>
              </fieldset>
            </div>
          </section>

          <section className="rd-card" aria-label="Conteúdo do resumo">
            <h2>Conteúdo do resumo</h2>
            <p className="muted">Cada pessoa vê apenas o que a permissão dela autoriza.</p>
            {data.tipos_disponiveis.map((t) => (
              <div className="toggle-row" key={t.chave}>
                <div><b>{t.nome}</b><small className="mono">{t.permissao}</small></div>
                <Switch checked={cfg.tipos.includes(t.chave)} onChange={() => muda({ tipos: alterna(cfg.tipos, t.chave) })} label={t.nome} />
              </div>
            ))}
          </section>

          <section className="rd-card" aria-label="Destinatários e canais">
            <h2>Destinatários e canais</h2>
            <div className="toggle-row">
              <div><b>No sino</b><small>Para todo usuário com a permissão <span className="mono">ia.usar</span></small></div>
              <Switch checked={cfg.sino} onChange={(v) => muda({ sino: v })} label="Resumo no sino" />
            </div>
            <div className="toggle-row">
              <div><b>Por e-mail</b><small>Apenas para usuários da empresa; nunca para endereços externos</small></div>
              <Switch checked={cfg.email} onChange={(v) => muda({ email: v })} label="Resumo por e-mail" />
            </div>
            {fora.length > 0 && <p className="muted" role="status" data-testid="resumo-saiu">Removidos da lista os que não podem mais receber o resumo: {sairam.join(", ")}. Salve para confirmar.</p>}
            {cfg.email && (
              <fieldset className="rd-dest">
                <legend>Destinatários do e-mail</legend>
                {data.usuarios.filter((u) => u.pode_receber).map((u) => (
                  <label key={u.id} className="ck">
                    <input type="checkbox" checked={cfg.destinatarios.includes(u.id)} onChange={() => muda({ destinatarios: alterna(cfg.destinatarios, u.id) })} /> {u.nome} <small className="muted">{u.email}</small>
                  </label>
                ))}
                {data.usuarios.every((u) => !u.pode_receber) && <small className="muted">Nenhum usuário tem a permissão de usar o Assistente de IA.</small>}
              </fieldset>
            )}
          </section>

          <section className="rd-card" aria-label="Gasto de IA">
            <div className="toggle-row">
              <div><b>Gasto de IA desta empresa</b><small>Teto diário compartilhado com o Assistente e o monitor de preços. O resumo tem uma reserva própria: ele é gerado mesmo que as conversas esgotem o teto.</small></div>
              <b className="num" data-testid="resumo-gasto">{uso.data ? `${usdDeMicro(uso.data.gasto_microusd)} hoje` : "—"}</b>
            </div>
          </section>
        </>
      )}
    </div>
  );
}
