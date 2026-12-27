import type { Schemas } from "@nitrous/api-client";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useParams } from "@tanstack/react-router";
import { useState } from "react";
import "./marketing.css";
import { chamarPublico, clientePublico } from "../../lib/publico";

const motivos = {
  frequencia: "Recebo e-mails demais",
  desinteresse: "Não tenho mais interesse",
  sem_pedido: "Nunca pedi para receber",
  outro: "Outro motivo",
} as const;

export function PreferenciasEmail() {
  const { token } = useParams({ strict: false }) as { token: string };
  const descadastro = window.location.pathname.startsWith("/d/");
  const params = { path: { token } };
  const [motivo, setMotivo] = useState<keyof typeof motivos>();
  const [pagina, setPagina] = useState<Schemas["PaginaConsentimentoEmail"]>();
  const leitura = useQuery({ queryKey: ["preferencias-email", token, descadastro], retry: false, queryFn: () => descadastro
    ? chamarPublico(clientePublico.GET("/publico/descadastro/{token}", { params }))
    : chamarPublico(clientePublico.GET("/publico/consentimento/{token}", { params })) });
  const confirmar = useMutation({
    mutationFn: (retorno?: string) => descadastro && !retorno
      ? chamarPublico(clientePublico.POST("/publico/descadastro/{token}/confirmar", { params, body: {} }))
      : chamarPublico(clientePublico.POST("/publico/consentimento/{token}", { params: { path: { token: retorno ?? token } }, body: {} })),
    onSuccess: setPagina,
  });
  const resposta = useMutation({
    mutationFn: ({ token, motivo }: { token: string; motivo: keyof typeof motivos }) =>
      chamarPublico(clientePublico.POST("/publico/descadastro/{token}/motivo", { params: { path: { token } }, body: { motivo } })),
  });
  const dados = pagina ?? leitura.data;
  return <main className="mk-publico mk-panel">
    <h1>Promoções por e-mail</h1>
    {leitura.isError && <p role="alert">Este link é inválido ou expirou.</p>}
    {leitura.isPending && <p role="status">Carregando preferências…</p>}
    {dados && <>
      <h2>{dados.empresa}</h2>
      <p>{dados.email}</p>
      {pagina ? <>
        <p role="status">{pagina.ativo ? "Você aceitou receber promoções por e-mail." : "Você deixou de receber promoções por e-mail."}</p>
        {pagina.retorno && <>
          <p>Avisos de compras, notas fiscais e boletos continuam sendo enviados normalmente.</p>
          {resposta.isSuccess ? <p role="status">Resposta enviada.</p> : <fieldset className="mk-panel">
            <legend>Motivo (opcional)</legend>
            {(Object.keys(motivos) as (keyof typeof motivos)[]).map((valor) =>
              <label className="mk-check" key={valor}><input type="radio" name="motivo" checked={valor === motivo}
                onChange={() => setMotivo(valor)} /> {motivos[valor]}</label>)}
            <button type="button" className="btn" disabled={!motivo || resposta.isPending}
              onClick={() => motivo && pagina.retorno && resposta.mutate({ token: pagina.retorno, motivo })}>Enviar resposta</button>
            {resposta.isError && <p role="alert">{resposta.error.message}</p>}
          </fieldset>}
          <button className="btn" disabled={confirmar.isPending || resposta.isPending} onClick={() => confirmar.mutate(pagina.retorno)}>Voltar a receber</button>
        </>}
      </> : <>
        <p>{descadastro ? "Confirme se deseja deixar de receber as promoções desta empresa." : "Autorize o envio de ofertas e novidades desta empresa para o seu e-mail. O cancelamento pode ser feito a qualquer momento."}</p>
        <button className="btn primary" disabled={confirmar.isPending} onClick={() => confirmar.mutate(undefined)}>{descadastro ? "Não quero mais receber" : "Quero receber promoções"}</button>
      </>}
    </>}
    {confirmar.isError && <p role="alert">{confirmar.error.message}</p>}
  </main>;
}
