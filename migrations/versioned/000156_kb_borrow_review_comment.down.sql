-- Migration: 000156_kb_borrow_review_comment (down)
ALTER TABLE kb_borrow_requests DROP COLUMN IF EXISTS review_comment;
