-- Install once in the New API database using psql. Supply delivery_password privately.
\set ON_ERROR_STOP on
BEGIN;
SET LOCAL lock_timeout = '3s';
SET LOCAL statement_timeout = '10s';
CREATE ROLE yingce_download LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT
    CONNECTION LIMIT 6 PASSWORD :'delivery_password';
ALTER ROLE yingce_download SET default_transaction_read_only = on;
ALTER ROLE yingce_download SET statement_timeout = '3s';
CREATE SCHEMA yingce_delivery;
REVOKE ALL ON SCHEMA yingce_delivery FROM PUBLIC;
GRANT USAGE ON SCHEMA yingce_delivery TO yingce_download;

-- Historical public task IDs have no unique constraint. Refuse ambiguous IDs,
-- including collisions between a video and a task owned by a different user.
CREATE FUNCTION yingce_delivery.video_address(public_id text) RETURNS text
LANGUAGE sql STABLE STRICT SECURITY DEFINER SET search_path = pg_catalog, pg_temp
AS $$
    WITH matches AS MATERIALIZED (
        SELECT t.platform, t.channel_id, t.status, t.private_data, t.data
        FROM public.tasks t
        WHERE t.task_id = public_id AND public_id ~ '^task_[a-zA-Z0-9_-]{12,80}$'
        LIMIT 2
    )
    SELECT t.data->>'video_url'
    FROM matches t JOIN public.channels c ON c.id = t.channel_id
    WHERE (SELECT count(*) FROM matches) = 1
      AND t.platform = 'yingce-video' AND t.status = 'SUCCESS'
      AND t.private_data::jsonb #>> '{execution,task_plugin,key}' = 'yingce-video'
      AND rtrim(c.base_url, '/') = 'https://yuxibox.xyz'
      AND (t.data->>'video_url') ~ '^https://(yuxibox[.]xyz/video/|v(5|26)-octo-download[.]jianying[.]com/)'
$$;
REVOKE ALL ON FUNCTION yingce_delivery.video_address(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION yingce_delivery.video_address(text) TO yingce_download;
COMMIT;
