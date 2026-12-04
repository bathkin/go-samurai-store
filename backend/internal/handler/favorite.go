package handler

import (
	"database/sql"
	"log"
	"net/http"
	"strconv"

	"github.com/bathkin/go-samurai-store/backend/internal/database"
	"github.com/gin-gonic/gin"
)

// getUserID はコンテキストからログインユーザーIDを取得する
// AuthMiddlewareが c.Set("user", claims) で保存した *JWTCustomClaims から取り出す
func getUserID(c *gin.Context) (int, bool) {
	v, exists := c.Get("user")
	if !exists {
		log.Println("getUserID: コンテキストに user がありません")
		return 0, false
	}
	claims, ok := v.(*JWTCustomClaims)
	if !ok || claims == nil {
		log.Printf("getUserID: 型が想定外です: %T", v)
		return 0, false
	}
	return claims.UserID, true
}

// お気に入り登録
type addFavoriteRequest struct {
	ProductID int `json:"productId" binding:"required"`
}

// お気に入り商品一覧を返す関数
// GET /api/favorites
func ListFavoritesHandler(c *gin.Context) {
	userID, ok := getUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "認証が必要です"})
		return
	}

	db := database.GetDB()

	// favoritesテーブルとproductsテーブルを結合し、レビュー集計も合わせて取得する
	query := `
		SELECT
			p.id,
			p.name,
			p.price,
			p.stock,
			p.image_url,
			p.updated_at,
			COALESCE(ROUND(AVG(r.score), 1), 0.0) AS review_avg,
			COALESCE(COUNT(r.id), 0) AS review_count
		FROM favorites AS f
		INNER JOIN products AS p ON f.product_id = p.id
		LEFT JOIN reviews AS r ON p.id = r.product_id
		WHERE f.user_id = ?
		GROUP BY p.id, p.name, p.price, p.stock, p.image_url, p.updated_at, f.created_at
		ORDER BY f.created_at DESC
	`
	rows, err := db.Query(query, userID)
	if err != nil {
		log.Printf("お気に入り一覧の取得エラー: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "サーバーエラーが発生しました"})
		return
	}
	defer rows.Close()

	// 0件でも null ではなく [] を返す
	products := []ProductListItem{}
	for rows.Next() {
		var p ProductListItem
		var imageUrl sql.NullString
		if err := rows.Scan(
			&p.ID,
			&p.Name,
			&p.Price,
			&p.Stock,
			&imageUrl,
			&p.UpdatedAt,
			&p.ReviewAvg,
			&p.ReviewCount,
		); err != nil {
			log.Printf("お気に入り商品のスキャンエラー: %v", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "サーバーエラーが発生しました"})
			return
		}
		if imageUrl.Valid {
			p.ImageURL = &imageUrl.String
		}
		products = append(products, p)
	}
	if err = rows.Err(); err != nil {
		log.Printf("お気に入り一覧データ取得中の行エラー: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "サーバーエラーが発生しました"})
		return
	}

	c.JSON(http.StatusOK, products)
}

// 商品をお気に入りに追加する関数
// POST /api/favorites
func AddFavoriteHandler(c *gin.Context) {
	userID, ok := getUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "認証が必要です"})
		return
	}

	var req addFavoriteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "商品IDが不正です"})
		return
	}

	db := database.GetDB()

	// 商品の存在を確認する
	var exists bool
	if err := db.QueryRow(
		`SELECT EXISTS (SELECT 1 FROM products WHERE id = ?)`, req.ProductID,
	).Scan(&exists); err != nil {
		log.Printf("商品存在確認エラー: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "サーバーエラーが発生しました"})
		return
	}
	if !exists {
		c.JSON(http.StatusNotFound, gin.H{"error": "商品が見つかりませんでした"})
		return
	}

	// INSERT IGNOREにより、登録済みでもエラーにならない
	if _, err := db.Exec(
		`INSERT IGNORE INTO favorites (user_id, product_id) VALUES (?, ?)`,
		userID, req.ProductID,
	); err != nil {
		log.Printf("お気に入り登録エラー: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "サーバーエラーが発生しました"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "お気に入りに追加しました"})
}

// 商品がお気に入り登録済みかどうかを返す関数
// GET /api/favorites/:productId
func GetFavoriteStatusHandler(c *gin.Context) {
	userID, ok := getUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "認証が必要です"})
		return
	}

	productID, err := strconv.Atoi(c.Param("productId"))
	if err != nil {
		log.Printf("不正な商品ID形式です: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "商品IDが不正です"})
		return
	}

	db := database.GetDB()

	var isFavorite bool
	if err := db.QueryRow(
		`SELECT EXISTS (SELECT 1 FROM favorites WHERE user_id = ? AND product_id = ?)`,
		userID, productID,
	).Scan(&isFavorite); err != nil {
		log.Printf("お気に入り状態取得エラー: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "サーバーエラーが発生しました"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"isFavorite": isFavorite})
}

// 商品をお気に入りから削除する関数
// DELETE /api/favorites/:productId
func RemoveFavoriteHandler(c *gin.Context) {
	userID, ok := getUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "認証が必要です"})
		return
	}

	productID, err := strconv.Atoi(c.Param("productId"))
	if err != nil {
		log.Printf("不正な商品ID形式です: %v", err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "商品IDが不正です"})
		return
	}

	db := database.GetDB()

	// 未登録でも結果は同じ（冪等）なので、削除件数はチェックしない
	if _, err := db.Exec(
		`DELETE FROM favorites WHERE user_id = ? AND product_id = ?`,
		userID, productID,
	); err != nil {
		log.Printf("お気に入り削除エラー: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "サーバーエラーが発生しました"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "お気に入りから削除しました"})
}
