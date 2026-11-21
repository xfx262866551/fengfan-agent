-- Migration: 000068_agent_trajectories (down)
DROP INDEX IF EXISTS idx_agent_trajectories_recent;
DROP TABLE IF EXISTS agent_trajectories;
