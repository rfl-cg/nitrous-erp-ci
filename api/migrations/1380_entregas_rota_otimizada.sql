-- +goose Up
-- ENT-03: a rota otimizada da carga. A carga guarda o resumo (km, minutos, de onde veio o cálculo e a saída da loja); cada parada guarda
-- o ponto no mapa e a chegada prevista. O ponto do endereço vem do cache de geocodificação (`geocodificacoes`), consultado uma vez por endereço.
ALTER TABLE entregas
  ADD COLUMN rota_km       numeric(8,1),             -- nulo: a rota nunca foi otimizada, ou a ordem mudou à mão depois
  ADD COLUMN rota_min      integer,                  -- minutos de direção
  ADD COLUMN rota_provedor text NOT NULL DEFAULT '', -- «osrm», «valhalla», «proximidade» (plano B) ou vazio
  ADD COLUMN rota_em       timestamptz,              -- quando foi otimizada (guarda também os pontos das paradas)
  ADD COLUMN origem_lat    double precision,         -- a loja, de onde a carga sai
  ADD COLUMN origem_lng    double precision;

ALTER TABLE entrega_paradas
  ADD COLUMN rota_lat  double precision,
  ADD COLUMN rota_lng  double precision,
  ADD COLUMN eta_min   integer,                      -- minutos desde a saída, contando a parada em cada entrega anterior
  ADD COLUMN trecho_km numeric(8,1);                 -- distância desde a parada anterior (ou da loja)

SELECT app_fk_tenant();

-- +goose Down
ALTER TABLE entrega_paradas DROP COLUMN rota_lat, DROP COLUMN rota_lng, DROP COLUMN eta_min, DROP COLUMN trecho_km;
ALTER TABLE entregas DROP COLUMN rota_km, DROP COLUMN rota_min, DROP COLUMN rota_provedor, DROP COLUMN rota_em, DROP COLUMN origem_lat, DROP COLUMN origem_lng;
