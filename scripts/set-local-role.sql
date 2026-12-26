-- 仅供本地开发。先正常注册，核对返回的 UID，再用有权修改角色的 MySQL 账号选择项目库。
-- 从仓库根目录启动 mysql，在同一连接中执行以下两行，替换尖括号部分。
-- SET @target_uid = <注册返回的 UID>, @target_role = 'admin';
-- SOURCE scripts/set-local-role.sql
-- 要撤销管理员权限，用同一 UID 和 'user' 重新执行两行。应用账号无需 UPDATE 权限。

-- 只接受完整的正整数 UID，避免 MySQL 把带有多余字符的输入转换成其他用户的 ID。
SET @target_uid = IF(CAST(@target_uid AS CHAR) REGEXP '^[1-9][0-9]{0,9}$',
                     CAST(@target_uid AS UNSIGNED), NULL);

UPDATE users
SET role = @target_role
WHERE id = @target_uid
  AND CAST(@target_role AS BINARY) IN ('admin', 'user');

-- 以回查结果为准。角色已符合预期时，UPDATE 影响 0 行也正常。
SELECT id, role FROM users WHERE id = @target_uid;
SET @target_uid = NULL, @target_role = NULL;
