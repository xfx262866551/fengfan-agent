-- 000083_wiki_portals.down.sql (任务179/A90)
DROP INDEX IF EXISTS idx_wiki_portals_status;
DROP INDEX IF EXISTS idx_wiki_portals_tenant;
DROP INDEX IF EXISTS idx_wiki_portals_slug;
DROP INDEX IF EXISTS idx_wiki_portals_kb_id;
DROP TABLE IF EXISTS wiki_portals;
