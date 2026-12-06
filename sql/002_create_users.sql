CREATE TABLE users (
    id INT AUTO_INCREMENT PRIMARY KEY,
    display_name VARCHAR(50) NOT NULL,
    password_hash VARCHAR(255 )NOT NULL,
    role VARCHAR(16) NOT NULL DEFAULT 'user',
    CONSTRAINT chk_user_role CHECK(
        CAST(role AS BINARY) IN ('user', 'admin')
    )
);