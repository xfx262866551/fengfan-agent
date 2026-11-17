-- Migration: 000064_kb_borrow_review_comment (down)
ALTER TABLE kb_borrow_requests DROP COLUMN review_comment;
