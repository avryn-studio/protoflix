-- +goose Up
-- A job relaunched by "Retry" had its attempts reset to 0 while attempt 1 stayed
-- recorded: every claim then collided with it and the job sat queued for ever.
-- Retry now keeps the count; the jobs already stuck get it back, with the same
-- budget on top.
UPDATE jobs
SET attempts = (SELECT MAX(a.attempt) FROM job_attempts a WHERE a.job_id = jobs.id),
    max_attempts = max_attempts + (SELECT MAX(a.attempt) FROM job_attempts a WHERE a.job_id = jobs.id)
WHERE state = 'queued'
  AND attempts < (SELECT MAX(a.attempt) FROM job_attempts a WHERE a.job_id = jobs.id);

-- +goose Down
SELECT 1;
